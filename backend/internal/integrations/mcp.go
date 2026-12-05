package integrations

import (
	"node-herder/internal/integrations/runtime"
	mcpint "node-herder/internal/mcp/integrations"
	model "node-herder/models/integrations"
)

// NewMCPSource adapts the sanitized integration runtime to the read-only MCP boundary.
// It copies only fields safe for tool/resource payloads; private inputs and credentials
// remain in the runtime DTO and are never mapped.
func NewMCPSource(service mcpRuntime) mcpint.Source {
	return &mcpSource{service: service}
}

type mcpRuntime interface {
	Instances() ([]runtime.InstanceDTO, error)
	Catalog() (runtime.CatalogDTO, error)
}

type mcpSource struct {
	service mcpRuntime
}

func (s *mcpSource) Instances() ([]mcpint.Instance, error) {
	if s.service == nil {
		return []mcpint.Instance{}, nil
	}
	instances, err := s.service.Instances()
	if err != nil {
		return nil, err
	}
	out := make([]mcpint.Instance, 0, len(instances))
	for _, instance := range instances {
		out = append(out, mcpint.Instance{
			ID:          instance.ID,
			Name:        instance.Name,
			ProviderKey: instance.ProviderKey,
			Status:      instance.Status,
			Enabled:     instance.Enabled,
			Continuous:  instance.Continuous,
			UpdatedAt:   instance.UpdatedAt,
			Sources:     append([]model.SourceReference(nil), instance.Sources...),
			Resources:   append([]model.Resource(nil), instance.Resources...),
			Error:       mcpFailure(instance.Error),
		})
	}
	return out, nil
}

func mcpFailure(failure *model.Failure) *mcpint.Failure {
	if failure == nil {
		return nil
	}
	return &mcpint.Failure{Code: failure.Code, Message: failure.Message}
}

func (s *mcpSource) Providers() ([]mcpint.Provider, error) {
	if s.service == nil {
		return []mcpint.Provider{}, nil
	}
	catalog, err := s.service.Catalog()
	if err != nil {
		return nil, err
	}
	out := make([]mcpint.Provider, 0, len(catalog.Providers))
	for _, provider := range catalog.Providers {
		out = append(out, mcpint.Provider{Key: provider.Key, Name: provider.Name, Type: provider.IntegrationType})
	}
	return out, nil
}
