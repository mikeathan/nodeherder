package runtime

// Owns integration service dependencies, worker lifecycle, reads and shared state.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"node-herder/internal/integrations/capabilities"
	"node-herder/internal/integrations/definitions"
	"node-herder/internal/integrations/operations"
	"node-herder/internal/integrations/transport/httpclient"
	model "node-herder/models/integrations"
	"node-herder/repository"
	"node-herder/utils"
	"node-herder/utils/storage"
)

// DefinitionFiles is the fixed-directory host YAML boundary, independent of runtime storage.
type DefinitionFiles interface {
	// Read returns exact YAML and its hash; missing/unreadable files return an error.
	Read(string) (string, string, error)
	// List returns canonical type/provider keys inside the configured host directory.
	List() ([]string, error)
	// Write compares the expected hash before replacing YAML; empty hash means create only.
	Write(string, string, string) error
	// Delete removes one definition only when its expected hash still matches.
	Delete(string, string) error
}

// Options supplies private storage, host definitions, clock and the policy-bound HTTP client.
type Options struct {
	Repository   *repository.IntegrationRepository
	Definitions  DefinitionFiles
	HTTP         operations.Doer
	Clock        utils.Clock
	Capabilities *capabilities.Registry
	Shipped      fs.FS
	// LocalDefinitions are providers built in code rather than read from a document.
	//
	// They are supplied by the composition root so this package never imports a specific
	// capability. Each is keyed by DefinitionKey() and resolves instead of a stored record.
	LocalDefinitions []model.Definition
	// LocalSource supplies input for a provider that performs no request.
	//
	// It is a function rather than a concrete type so this package stays transport-agnostic: the
	// runtime does not learn what an observation is, only that some providers publish a value
	// instead of fetching one. Nil disables local providers, which is the correct behaviour for the
	// editor and test paths that have no hub behind them.
	LocalSource func() (any, error)
}

// Service owns admission, four workers and a local-only janitor. All provider work is explicitly
// admitted by a mutation; GET, startup and the janitor never poll an external provider.
type Service struct {
	shipped             fs.FS
	capabilities        *capabilities.Registry
	compiler            *definitions.Compiler
	mu                  sync.Mutex
	repo                *repository.IntegrationRepository
	files               DefinitionFiles
	http                operations.Doer
	clock               utils.Clock
	ctx                 context.Context
	cancel              context.CancelFunc
	wg                  sync.WaitGroup
	queue               chan string
	running             map[string]context.CancelFunc
	closed              bool
	closeDone           chan struct{}
	publicationFailures map[string]publicationFailure
	availability        *model.Failure
	providerDeadlines   map[string]time.Time
	janitor             utils.Timer
	refreshTimer        utils.Timer
	localSource         func() (any, error)
	localDefinitions    []model.Definition
	localCompiled       map[string]*definitions.Compiled
	// observerMu guards the optional post-commit publication and signal-config observers
	// independently of s.mu so callbacks never run under the service lock.
	observerMu           sync.RWMutex
	publicationObserver  func(PublicationEvent)
	signalConfigObserver func(SignalConfigChange)
}

// NewService loads local state and starts owned workers; it performs no provider request.
func NewService(parent context.Context, o Options) (*Service, error) {
	if o.Capabilities == nil {
		return nil, errors.New("integration capabilities registry is required")
	}
	if o.Repository == nil || o.Definitions == nil {
		return nil, errors.New("integration repositories are required")
	}
	if o.Clock == nil {
		o.Clock = utils.NewRealClock()
	}
	if o.HTTP == nil {
		o.HTTP = httpclient.NewHTTPClient()
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Service{
		capabilities: o.Capabilities, compiler: definitions.NewCompiler(o.Capabilities),
		repo:              o.Repository,
		files:             o.Definitions,
		shipped:           o.Shipped,
		http:              o.HTTP,
		clock:             o.Clock,
		ctx:               ctx,
		cancel:            cancel,
		queue:             make(chan string, 64),
		running:           map[string]context.CancelFunc{},
		providerDeadlines: map[string]time.Time{},
		localSource:       o.LocalSource,
		localDefinitions:  append([]model.Definition(nil), o.LocalDefinitions...),
		localCompiled:     map[string]*definitions.Compiled{},
	}
	// Local providers are installed before any definition is read, so an instance referring to one
	// resolves on the first pass rather than reporting a missing provider.
	if e := s.installLocalDefinitions(); e != nil {
		return nil, e
	}
	if e := s.loadDefinitions(); e != nil {
		cancel()
		return nil, e
	}
	if e := s.recoverOperations(); e != nil {
		cancel()
		return nil, e
	}
	for n := 0; n < 4; n++ {
		s.wg.Add(1)
		go s.worker()
	}
	s.scheduleCleanup()
	s.scheduleRefresh()
	return s, nil
}

// DegradedService preserves a readable availability report when private storage cannot open.
func DegradedService(code string) *Service {
	message := "Integrations are unavailable. Check the persistent key, data and configuration mounts."
	switch code {
	case "key_unavailable":
		message = "Integrations cannot open their storage key. Check the persistent key volume or restore the matching key backup."
	case "storage_unavailable":
		message = "Integrations cannot open their saved data. Check the data mount, permissions and matching storage key; another backend may already be using this database."
	case "config_directory_unwritable":
		message = "Integrations cannot access their provider configuration directory. Check that the configuration mount is writable."
	}
	return &Service{availability: model.Fail(code, message)}
}

// ready rejects actions when startup failed or the service has already
// closed. The caller holds s.mu.
func (s *Service) ready() error {
	if s.availability != nil {
		return s.availability
	}
	if s.closed || s.ctx != nil && s.ctx.Err() != nil {
		return model.Fail("service_unavailable", "Integrations are shutting down.")
	}
	return nil
}

// Snapshot opens a consistent read view of integration storage for backup. A degraded
// service has no repository and reports that rather than returning an empty archive.
func (s *Service) Snapshot() (storage.Snapshot, error) {
	if s.repo == nil {
		return storage.Snapshot{}, errors.New("integration storage is unavailable")
	}
	return s.repo.Snapshot()
}

// StorageAvailable reports whether integration storage is open and available for
// online maintenance actions such as compaction. Degraded or closing services
// return false so callers do not treat an unavailable store as empty.
func (s *Service) StorageAvailable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.repo != nil && s.availability == nil && !s.closed && (s.ctx == nil || s.ctx.Err() == nil)
}

// Compact rewrites the encrypted integration database in place while the service
// is running. It returns a bounded unavailable error for degraded, closing or
// closed storage and never changes encryption keys or logical records.
func (s *Service) Compact() (storage.CompactionResult, error) {
	// Snapshot lifecycle state under the lock, then release it before the
	// repository's own lifecycle gate serialises compaction with Close.
	s.mu.Lock()
	repo := s.repo
	err := s.ready()
	s.mu.Unlock()
	if repo == nil {
		return storage.CompactionResult{}, errors.New("integration storage is unavailable")
	}
	if err != nil {
		return storage.CompactionResult{}, err
	}
	return repo.Compact()
}

// Close cancels and joins work before closing the database; a deadline leaves active writers intact.
func (s *Service) Close(ctx context.Context) error {
	if s.repo == nil {
		return nil
	}
	s.mu.Lock()
	if s.closeDone == nil {
		s.closeDone = make(chan struct{})
		s.closed = true
		s.cancel()
		if s.janitor != nil {
			s.janitor.Stop()
		}
		if s.refreshTimer != nil {
			s.refreshTimer.Stop()
		}
		for _, cancel := range s.running {
			cancel()
		}
		if client, ok := s.http.(interface{ CloseIdleConnections() }); ok {
			client.CloseIdleConnections()
		}
		operations.ClearOAuthTokenCache()
		go func() { s.wg.Wait(); close(s.closeDone) }()
	}
	done := s.closeDone
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return fmt.Errorf("integrations shutdown did not finish: %w", ctx.Err())
	case <-done:
		return s.repo.Close()
	}
}

// Status reports runtime availability and scheduler depth for health collection.
// It never calls a provider and never returns connection inputs or credentials.
func (s *Service) Status() StatusDTO {
	s.mu.Lock()
	defer s.mu.Unlock()
	shuttingDown := s.closed || s.ctx != nil && s.ctx.Err() != nil
	status := StatusDTO{
		Available:  s.availability == nil && !shuttingDown,
		QueueDepth: len(s.queue),
		Running:    len(s.running),
		Capacity:   cap(s.queue),
	}
	if s.availability != nil {
		status.Error = s.availability.Message
	} else if shuttingDown {
		status.Error = "Integrations are shutting down."
	}
	return status
}

// Catalog lists supported types and local provider definitions without network I/O.
func (s *Service) Catalog() (CatalogDTO, error) {
	result := CatalogDTO{
		Available: s.availability == nil,
		Error:     s.availability,
		Types:     []TypeDTO{},
		Providers: []ProviderDTO{},
	}
	seenTypes := map[string]bool{}
	for _, descriptor := range s.capabilities.Descriptors() {
		if seenTypes[descriptor.IntegrationType] {
			continue
		}
		seenTypes[descriptor.IntegrationType] = true
		result.Types = append(result.Types, TypeDTO{ID: descriptor.IntegrationType, Name: descriptor.Name, Description: descriptor.Description})
	}
	if s.repo == nil {
		return result, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.repo.View(func(tx *repository.IntegrationTx) error {
		counts := map[string]int{}
		worst := map[string]string{}
		if e := tx.Each("instances", func(_ string, b []byte) error {
			var instance model.Instance
			if e := repository.DecodeIntegrationRecord(b, &instance); e != nil {
				return e
			}
			typeID := strings.Split(instance.DefinitionKey, "/")[0]
			if typeID == "" {
				return nil
			}
			counts[typeID]++
			worst[typeID] = catalogWorstStatus(worst[typeID], catalogInstanceStatus(instance))
			return nil
		}); e != nil {
			return e
		}
		for index := range result.Types {
			if counts[result.Types[index].ID] > 0 {
				result.Types[index].ConfiguredCount = counts[result.Types[index].ID]
				result.Types[index].WorstStatus = worst[result.Types[index].ID]
			}
		}
		// Local providers are listed alongside authored ones so "Add integration" offers them the
		// same way. They carry no credential requirement, which is what makes their setup a single
		// action rather than a form.
		for _, compiled := range s.localProviders() {
			d := compiled.Definition
			result.Providers = append(result.Providers, ProviderDTO{
				Key:             definitions.DefinitionKey(d),
				ID:              d.ID,
				Name:            d.Name,
				IntegrationType: d.IntegrationType,
				Origin:          "local",
				// Available means "can be added", not "has a live source this instant". Reporting it
				// from the source would make the provider disappear from the catalog whenever the
				// source was momentarily unwired, which is exactly when an operator is looking for it.
				Available: true,
			})
		}
		return tx.Each("definitions", func(_ string, b []byte) error {
			var r model.DefinitionRecord
			if e := repository.DecodeIntegrationRecord(b, &r); e != nil {
				return e
			}
			c, e := s.compiler.CompileYAML(r.YAML)
			if e != nil {
				typeID, providerID, _ := strings.Cut(r.Key, "/")
				result.Providers = append(result.Providers, ProviderDTO{
					Key:             r.Key,
					ID:              providerID,
					IntegrationType: typeID,
					Name:            r.Key,
					Available:       false,
					DiskError:       r.DiskError,
				})
				return nil
			}
			d := c.Definition
			result.Providers = append(result.Providers, ProviderDTO{
				Key:                   r.Key,
				ID:                    d.ID,
				Name:                  d.Name,
				IntegrationType:       d.IntegrationType,
				Origin:                c.Origin,
				Available:             r.DiskError == "",
				DiskError:             r.DiskError,
				RequiresCredential:    d.Auth.RequiresCredential(),
				RefreshDefaultSeconds: d.Policy.RefreshDefaultSeconds,
				RefreshMinSeconds:     d.Policy.RefreshMinSeconds,
			})
			return nil
		})
	})
	return result, err
}

// definition reads and compiles the active stored provider definition for the transaction.
func (s *Service) definition(tx *repository.IntegrationTx, key string) (model.DefinitionRecord, *definitions.Compiled, error) {
	// A local provider has no stored record: it is compiled in, so it is resolved first and reported
	// with a synthesised record that carries no disk error.
	if compiled, ok := s.localDefinition(key); ok {
		return model.DefinitionRecord{
			Key:      key,
			YAML:     compiled.YAML,
			Hash:     compiled.Hash,
			Revision: compiled.Revision,
		}, compiled, nil
	}
	var r model.DefinitionRecord
	ok, e := tx.Get("definitions", key, &r)
	if e != nil {
		return r, nil, e
	}
	if !ok {
		return r, nil, model.Fail("not_found", "Provider not found.")
	}
	c, e := s.compiler.CompileYAML(r.YAML)
	if c != nil {
		c.Revision = r.Revision
	}
	return r, c, e
}

// revisionETag identifies a particular setup or instance revision for conditional updates.
func revisionETag(kind, id string, revision uint64) string {
	return fmt.Sprintf(`"%s:%s:%d"`, kind, id, revision)
}

// checkRevision rejects a missing or stale revision before applying a change.
func checkRevision(expected, actual string) error {
	if expected == "" {
		return model.Fail("precondition_required", "Reload this page before saving changes.")
	}
	if expected != actual {
		return model.Fail("revision_conflict", "This item changed in another session. Reload it before saving.")
	}
	return nil
}

// instanceDTO builds a sanitized instance view without exposing private credential values.
func (s *Service) instanceDTO(i model.Instance) InstanceDTO {
	// A local provider's resource is resolved here rather than read from the record (ADR-005). Its
	// value is the hub's current state, so a stored copy is stale by construction and nothing would
	// refresh it. Resolving on read is what makes the integration page, the board row and a Home
	// tile agree: they all derive from the same snapshot instead of from three different moments.
	compiled, local := s.localDefinition(i.DefinitionKey)
	status := "ready"
	if i.Snapshot == nil && !local {
		status = "pending"
	}
	// A local provider with no compiled definition is a missing wiring, not a pending refresh, and
	// saying "pending" would describe it as something that resolves on its own.
	if local && compiled == nil {
		status = "unavailable"
	}
	if i.LastError != nil {
		status = i.LastError.Code
	}
	if !i.Enabled {
		status = "disabled"
	}
	if diagnostic, ok := s.publicationFailures[i.OperationID]; ok && diagnostic.Generation == i.Generation {
		i.LastError = diagnostic.Error
		status = "save_failed"
	}
	resources := []model.Resource{}
	sources := []model.SourceReference{}
	switch {
	case local && compiled != nil && i.Enabled:
		// Disabled means nobody is reading the radio, so there is no current value to show. Resolving
		// anyway would present a census of a source that is not being observed.
		result, err := s.resolveLocalForRead(i, compiled)
		if err != nil {
			// Not persisted: "the sensor is unreachable" is a live condition, and a restart does not
			// fix or create one. It is reported so the operator can act on it now.
			i.LastError = failureOf(err)
			status = i.LastError.Code
			break
		}
		var references []model.SourceReference
		references, err = s.capabilities.Sources(result.Resource)
		if err != nil {
			i.LastError = failure(err)
			status = i.LastError.Code
			break
		}
		// The read succeeded, so any failure recorded by the last probe is no longer true. It is kept
		// on the record (it is the only evidence that the source was ever down) but must not be
		// reported: `publishLocal` writes it, so without this a source that failed once while being
		// added stayed "attention" forever — and the controls that would clear it are hidden for a
		// continuous provider.
		i.LastError = nil
		status = "ready"
		resources = append(resources, result.Resource)
		sources = append(sources, references...)
	case local:
		// A local provider never exposes a stored census, enabled or not. ADR-005 says the value is
		// resolved on read precisely because a stored copy is stale by construction; projecting one
		// here for a disabled (or unwired) instance reintroduced the frozen census the design exists
		// to remove, and it appeared as a populated card for a radio nobody is reading. Status was
		// already decided above from `compiled` and `Enabled`.
	case i.Snapshot != nil:
		projected, err := s.projectResource(*i.Snapshot, s.clock.Now())
		if err == nil {
			var references []model.SourceReference
			references, err = s.capabilities.Sources(projected)
			if err == nil {
				resources = append(resources, projected)
				sources = append(sources, references...)
			}
		}
		if err != nil {
			i.LastError = failure(err)
			status = i.LastError.Code
		}
	}
	slots := []string{}
	for slot := range i.Credentials {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	var schedule *ScheduleDTO
	if i.Schedule != nil {
		schedule = &ScheduleDTO{
			Enabled:             i.Schedule.Enabled,
			IntervalSeconds:     i.Schedule.IntervalSeconds,
			LastAttemptAt:       i.Schedule.LastAttemptAt,
			LastSuccessAt:       i.Schedule.LastSuccessAt,
			LastFailureAt:       i.Schedule.LastFailureAt,
			ConsecutiveFailures: i.Schedule.ConsecutiveFailures,
		}
		if i.Schedule.Enabled && !i.Schedule.NextDueAt.IsZero() {
			due := i.Schedule.NextDueAt
			schedule.NextDueAt = &due
		}
	}
	return InstanceDTO{
		Sources:              sources,
		CredentialSlots:      slots,
		Runs:                 recentRuns(i.Runs, s.clock.Now()),
		Schedule:             schedule,
		ID:                   i.ID,
		Name:                 i.Name,
		ProviderKey:          i.DefinitionKey,
		Revision:             i.Revision,
		ETag:                 revisionETag("instance", i.ID, i.Revision),
		Enabled:              i.Enabled,
		Continuous:           local,
		Status:               status,
		Postcode:             i.Inputs[i.SearchInput],
		OperationID:          i.OperationID,
		CredentialConfigured: len(i.Credentials) > 0,
		Resources:            resources,
		Error:                i.LastError,
		UpdatedAt:            i.UpdatedAt,
	}
}

// setupDTO builds a sanitized setup view and projects any saved preview.
func (s *Service) setupDTO(p model.Setup) SetupDTO {
	postcode := ""
	configured := false
	if c, e := s.compiler.CompileYAML(p.DefinitionYAML); e == nil {
		configured = credentialsConfigured(c.Definition, p.Credentials)
		postcode = p.Inputs[c.Definition.Setup.Search.Input]
	}
	if p.Preview != nil {
		projected, err := s.projectResource(*p.Preview, s.clock.Now())
		if err != nil {
			p.Preview = nil
			p.LastError = failure(err)
			p.Status = "error"
		} else {
			p.Preview = &projected
		}
	}
	slots := make([]string, 0, len(p.Credentials))
	for slot := range p.Credentials {
		slots = append(slots, slot)
	}
	sort.Strings(slots)

	return SetupDTO{
		ID:                   p.ID,
		Revision:             p.Revision,
		ETag:                 revisionETag("setup", p.ID, p.Revision),
		ProviderKey:          p.DefinitionKey,
		Status:               p.Status,
		Choices:              p.Choices,
		Postcode:             postcode,
		InstanceID:           p.InstanceID,
		OperationID:          p.OperationID,
		ExpiresAt:            p.ExpiresAt,
		CredentialConfigured: configured,
		CredentialSlots:      slots,
		Error:                p.LastError,
		Preview:              p.Preview,
	}
}

// operationDTO removes private attempt details from the returned operation view.
func operationDTO(o model.Operation) OperationDTO {
	return OperationDTO{
		ID:         o.ID,
		Status:     o.Status,
		Kind:       o.Kind,
		SetupID:    o.SetupID,
		InstanceID: o.InstanceID,
		RetryAt:    o.RetryAt,
		ExpiresAt:  o.ExpiresAt,
		Error:      o.LastError,
	}
}

// Instances returns shared, redacted connection summaries and current read-time projections.
func (s *Service) Instances() ([]InstanceDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.ready(); e != nil {
		return nil, e
	}
	out := []InstanceDTO{}
	e := s.repo.View(func(tx *repository.IntegrationTx) error {
		return tx.Each("instances", func(_ string, b []byte) error {
			var i model.Instance
			if e := repository.DecodeIntegrationRecord(b, &i); e != nil {
				return e
			}
			out = append(out, s.instanceDTO(i))
			return nil
		})
	})
	return out, e
}

// Instance reads one connection without refreshing its provider.
func (s *Service) Instance(id string) (InstanceDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out InstanceDTO
	if e := s.ready(); e != nil {
		return out, e
	}
	e := s.repo.View(func(tx *repository.IntegrationTx) error {
		var i model.Instance
		ok, e := tx.Get("instances", id, &i)
		if e != nil {
			return e
		}
		if !ok {
			return model.Fail("not_found", "Integration not found.")
		}
		out = s.instanceDTO(i)
		return nil
	})
	return out, e
}

// Operation reads durable progress and any uncommitted-publication diagnostic.
func (s *Service) Operation(id string) (OperationDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out OperationDTO
	if e := s.ready(); e != nil {
		return out, e
	}
	e := s.repo.View(func(tx *repository.IntegrationTx) error {
		var o model.Operation
		ok, e := tx.Get("operations", id, &o)
		if e != nil {
			return e
		}
		if !ok {
			return model.Fail("not_found", "Operation not found.")
		}
		out = operationDTO(o)
		if diagnostic, ok := s.publicationFailures[o.ID]; ok && diagnostic.Generation == o.Generation {
			out.Error = diagnostic.Error
			out.Status = "save_failed"
		}
		return nil
	})
	return out, e
}
func (s *Service) enqueue(id string) {
	delete(s.publicationFailures, id)
	if s.ctx == nil {
		return
	}
	// A shutdown may cancel the context while accepted work is still durable. Do not wedge the
	// caller on a full queue; restart recovery marks the unclaimed operation retryable.
	select {
	case s.queue <- id:
	case <-s.ctx.Done():
	}
}

// hasCapacity checks worker queue capacity before admitting durable work.
func (s *Service) hasCapacity() error {
	if len(s.queue) >= cap(s.queue) {
		return model.Fail("busy", "Integrations are busy. Try again shortly.")
	}
	return nil
}

// recentRuns bounds retained run history by age and count.
func recentRuns(runs []model.RunSummary, now time.Time) []model.RunSummary {
	out := []model.RunSummary{}
	for _, r := range runs {
		if r.At.After(now.Add(-7 * 24 * time.Hour)) {
			out = append(out, r)
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out
}

// recordRun adds a sanitized operation outcome to an instance history.
func (s *Service) recordRun(i *model.Instance, o model.Operation, outcome, message string) {
	runs := []model.RunSummary{}
	for _, r := range i.Runs {
		if r.OperationID != o.ID {
			runs = append(runs, r)
		}
	}
	runs = append(runs, model.RunSummary{OperationID: o.ID, Kind: o.Kind, Trigger: o.Trigger, Outcome: outcome, Message: message, At: s.clock.Now().UTC()})
	i.Runs = recentRuns(runs, s.clock.Now())
}
