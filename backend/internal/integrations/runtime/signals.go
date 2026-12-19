package runtime

import (
	"encoding/json"
	"time"

	model "node-herder/models/integrations"
	"node-herder/repository"
	"node-herder/utils"
)

// SignalConfigChange reports a committed integration instance or provider-definition change
// that can affect automation signal references. InstanceID is set for one instance update or
// removal; an empty InstanceID means the provider definition catalog changed. Removed clears
// automation baselines for that instance. Callbacks run synchronously after the service lock
// is released and must return promptly.
type SignalConfigChange struct {
	InstanceID string
	Removed    bool
}

// SetSignalConfigObserver installs the single post-commit signal-configuration observer.
// Nil clears it. Registration and clearing are safe against concurrent mutations.
func (s *Service) SetSignalConfigObserver(observer func(SignalConfigChange)) {
	s.observerMu.Lock()
	s.signalConfigObserver = observer
	s.observerMu.Unlock()
}

// emitSignalConfigChange invokes the registered observer outside the service mutex, containing
// panics so a faulty observer cannot break an integration mutation.
func (s *Service) emitSignalConfigChange(change SignalConfigChange) {
	s.observerMu.RLock()
	observer := s.signalConfigObserver
	s.observerMu.RUnlock()
	if observer == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			utils.LogErrorf("integration signal-config observer panicked: %v", recovered)
		}
	}()
	observer(change)
}

// SignalDTO is one automation-readable capability signal with its current optional projected
// value. It carries descriptors and typed scalars only, never provider inputs or raw payloads.
type SignalDTO struct {
	ID        string               `json:"id"`
	Label     string               `json:"label"`
	Kind      model.SignalKind     `json:"kind"`
	Unit      string               `json:"unit,omitempty"`
	Ordered   bool                 `json:"ordered,omitempty"`
	Options   []model.SignalOption `json:"options,omitempty"`
	Available bool                 `json:"available"`
	Value     *model.SignalValue   `json:"value,omitempty"`
}

// SignalInstanceDTO is one configured integration that contributes automation signals.
type SignalInstanceDTO struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	ProviderKey string      `json:"provider_key"`
	Capability  string      `json:"capability"`
	Enabled     bool        `json:"enabled"`
	Status      string      `json:"status"`
	Freshness   string      `json:"freshness,omitempty"`
	UpdatedAt   time.Time   `json:"updated_at"`
	Signals     []SignalDTO `json:"signals"`
}

// SignalCatalogDTO is the sanitized authenticated editor view of installed integration signals.
type SignalCatalogDTO struct {
	Instances []SignalInstanceDTO `json:"instances"`
}

// SignalCatalog enumerates configured instances whose capability declares automation signals.
// It projects saved resources on read and performs no provider request; missing, stale,
// disabled or failed data keeps descriptors visible but marks values unavailable.
func (s *Service) SignalCatalog() (SignalCatalogDTO, error) {
	out := SignalCatalogDTO{Instances: []SignalInstanceDTO{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return out, err
	}
	err := s.repo.View(func(tx *repository.IntegrationTx) error {
		return tx.Each("instances", func(_ string, data []byte) error {
			var instance model.Instance
			if err := repository.DecodeIntegrationRecord(data, &instance); err != nil {
				return err
			}
			entry, ok := s.signalInstance(tx, instance)
			if ok {
				out.Instances = append(out.Instances, entry)
			}
			return nil
		})
	})
	return out, err
}

// signalInstance builds one sanitized catalog entry. It skips local providers, missing
// definitions and capabilities without declared automation signals.
func (s *Service) signalInstance(tx *repository.IntegrationTx, instance model.Instance) (SignalInstanceDTO, bool) {
	if _, local := s.localDefinition(instance.DefinitionKey); local {
		return SignalInstanceDTO{}, false
	}
	_, compiled, err := s.definition(tx, instance.DefinitionKey)
	if err != nil || compiled == nil {
		return SignalInstanceDTO{}, false
	}
	descriptors, err := s.capabilities.SignalDescriptors(compiled.Definition.Capability)
	if err != nil || len(descriptors) == 0 {
		return SignalInstanceDTO{}, false
	}
	instanceDTO := s.instanceDTO(instance)
	signals := make([]SignalDTO, 0, len(descriptors))
	freshness := ""
	var projected *model.Resource
	if len(instanceDTO.Resources) > 0 {
		resource := instanceDTO.Resources[0]
		freshness = resourceFreshness(resource)
		projected = &resource
	}
	usable := projected != nil && freshness == "fresh" && instanceDTO.Enabled && instanceDTO.Status == "ready"
	for _, descriptor := range descriptors {
		signal := SignalDTO{
			ID: descriptor.ID, Label: descriptor.Label, Kind: descriptor.Kind,
			Unit: descriptor.Unit, Ordered: descriptor.Ordered,
			Options: append([]model.SignalOption(nil), descriptor.Options...),
		}
		if usable && descriptor.ID != "" {
			value, present, readErr := s.capabilities.ReadSignal(*projected, descriptor.ID)
			if readErr == nil && present {
				copied := value
				signal.Available = true
				signal.Value = &copied
			}
		}
		signals = append(signals, signal)
	}
	return SignalInstanceDTO{
		ID: instanceDTO.ID, Name: instanceDTO.Name, ProviderKey: instanceDTO.ProviderKey,
		Capability: compiled.Definition.Capability, Enabled: instanceDTO.Enabled,
		Status: instanceDTO.Status, Freshness: freshness, UpdatedAt: instanceDTO.UpdatedAt,
		Signals: signals,
	}, true
}

// SignalDescriptors returns the descriptors declared for a configured instance's capability.
// It reads only local configuration/metadata and never projects values or contacts providers.
func (s *Service) SignalDescriptors(instanceID string) ([]model.SignalDescriptor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return nil, err
	}
	var descriptors []model.SignalDescriptor
	err := s.repo.View(func(tx *repository.IntegrationTx) error {
		var instance model.Instance
		ok, err := tx.Get("instances", instanceID, &instance)
		if err != nil {
			return err
		}
		if !ok {
			return model.Fail("not_found", "Integration not found.")
		}
		if _, local := s.localDefinition(instance.DefinitionKey); local {
			return nil
		}
		_, compiled, err := s.definition(tx, instance.DefinitionKey)
		if err != nil || compiled == nil {
			return nil
		}
		resolved, err := s.capabilities.SignalDescriptors(compiled.Definition.Capability)
		if err != nil {
			return err
		}
		descriptors = resolved
		return nil
	})
	return descriptors, err
}

// ReadSignal returns one fresh projected signal value for an enabled, ready integration
// instance. Missing/unavailable values return ok=false with no error; not found, disabled,
// stale, uninstalled capability, failed publication and unknown signal failures return
// bounded model.Failure errors.
func (s *Service) ReadSignal(instanceID, signal string) (model.SignalValue, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return model.SignalValue{}, false, err
	}
	return s.readSignalLocked(instanceID, nil, signal)
}

// ReadResourceSignal extracts one signal from a specific committed publication snapshot while
// revalidating the instance and recomputing freshness at evaluation time. A publication queued
// before an instance was deleted, disabled, failed or became stale must not still fire or
// satisfy a condition. The snapshot itself is projected with the current clock, never trusted
// from its previously stored freshness header.
func (s *Service) ReadResourceSignal(instanceID string, resource model.Resource, signal string) (model.SignalValue, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return model.SignalValue{}, false, err
	}
	return s.readSignalLocked(instanceID, &resource, signal)
}

// readSignalLocked performs one bounded read under the service lock. A nil publication selects
// the instance's current saved snapshot; a non-nil publication selects that committed overlay.
func (s *Service) readSignalLocked(instanceID string, publication *model.Resource, signal string) (model.SignalValue, bool, error) {
	var value model.SignalValue
	var present bool
	err := s.repo.View(func(tx *repository.IntegrationTx) error {
		var instance model.Instance
		ok, err := tx.Get("instances", instanceID, &instance)
		if err != nil {
			return err
		}
		if !ok {
			return model.Fail("not_found", "Integration not found.")
		}
		if !instance.Enabled {
			return model.Fail("disabled", "The integration is disabled.")
		}
		if instance.LastError != nil || instance.Snapshot == nil {
			return model.Fail("unavailable", "This integration value is unavailable.")
		}
		if diagnostic, failed := s.publicationFailures[instance.OperationID]; failed && diagnostic.Generation == instance.Generation {
			return model.Fail("unavailable", "This integration value is unavailable.")
		}
		if _, local := s.localDefinition(instance.DefinitionKey); local {
			return model.Fail("unavailable", "This integration value is unavailable.")
		}
		if _, compiled, err := s.definition(tx, instance.DefinitionKey); err != nil || compiled == nil {
			return model.Fail("unavailable", "This integration value is unavailable.")
		}
		source := *instance.Snapshot
		if publication != nil {
			source = *publication
		}
		projected, err := s.projectResource(source, s.clock.Now())
		if err != nil {
			return model.Fail("unavailable", "This integration value is unavailable.")
		}
		if resourceFreshness(projected) != "fresh" {
			return model.Fail("stale", "The integration data is not fresh.")
		}
		value, present, err = s.capabilities.ReadSignal(projected, signal)
		return err
	})
	return value, present, err
}

// resourceFreshness reads the normalized freshness header every projected capability resource
// publishes. Unknown/corrupt values are treated as not fresh.
func resourceFreshness(resource model.Resource) string {
	data, err := resource.MarshalJSON()
	if err != nil {
		return ""
	}
	var header struct {
		Freshness string `json:"freshness"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return ""
	}
	switch header.Freshness {
	case "fresh", "stale":
		return header.Freshness
	default:
		return ""
	}
}
