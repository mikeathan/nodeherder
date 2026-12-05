package integrations

import (
	"sort"
	"strings"

	"node-herder/internal/mcp/resolver"
	model "node-herder/models/integrations"
)

const maxCandidates = 10

// Service adapts the integration runtime to the read-only MCP contract. It never starts
// provider work; every method only reads saved, sanitized application DTOs.
type Service struct {
	source Source
	scorer *resolver.Scorer
}

// New returns an adapter over source.
func New(source Source) *Service {
	return &Service{source: source, scorer: resolver.NewScorer(resolver.DefaultTokenConfig)}
}

// List returns configured integrations, optionally filtered by type/provider prefix.
func (s *Service) List(typeFilter string) ([]Summary, error) {
	instances, err := s.source.Instances()
	if err != nil {
		return nil, err
	}
	providers := s.providerIndex()
	filter := strings.ToLower(strings.TrimSpace(typeFilter))
	out := make([]Summary, 0, len(instances))
	for _, instance := range instances {
		summary := summarize(instance, providers)
		if filter != "" && strings.ToLower(summary.Type) != filter && !strings.HasPrefix(strings.ToLower(summary.ProviderKey), filter+"/") {
			continue
		}
		out = append(out, summary)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Query resolves one configured integration by exact ID/name or token match and returns
// its sanitized detail. It never refreshes or contacts a provider.
func (s *Service) Query(target string) (Result, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return Result{Status: "error", Error: &ToolError{Code: "validation_error", Message: "target_name is required"}}, nil
	}
	instances, err := s.source.Instances()
	if err != nil {
		return Result{}, err
	}
	providers := s.providerIndex()
	summaries := make([]Summary, 0, len(instances))
	byID := make(map[string]Instance, len(instances))
	for _, instance := range instances {
		summaries = append(summaries, summarize(instance, providers))
		byID[instance.ID] = instance
	}

	exact := make([]Summary, 0, 1)
	for _, summary := range summaries {
		if strings.EqualFold(summary.ID, target) {
			return s.detail(byID[summary.ID], providers), nil
		}
		if strings.EqualFold(summary.Name, target) {
			exact = append(exact, summary)
		}
	}
	if len(exact) == 1 {
		return s.detail(byID[exact[0].ID], providers), nil
	}
	if len(exact) > 1 {
		candidates := make([]Candidate, 0, len(exact))
		for _, summary := range exact {
			candidates = append(candidates, Candidate{ID: summary.ID, Name: summary.Name, Type: summary.Type, Score: 1})
		}
		return Result{Status: "ambiguous", Candidates: candidates}, nil
	}

	candidates := s.candidates(target, summaries)
	if len(candidates) == 0 {
		return Result{Status: "error", Error: &ToolError{Code: "not_found", Message: "integration not found"}}, nil
	}
	if len(candidates) > 1 && s.scorer.IsAmbiguous(scores(candidates)) {
		return Result{Status: "ambiguous", Candidates: candidates}, nil
	}
	return s.detail(byID[candidates[0].ID], providers), nil
}

func (s *Service) detail(instance Instance, providers map[string]Provider) Result {
	summary := summarize(instance, providers)
	resources := make([]model.Resource, len(instance.Resources))
	copy(resources, instance.Resources)
	sources := make([]model.SourceReference, len(instance.Sources))
	copy(sources, instance.Sources)
	return Result{
		Status: "success",
		Data: QueryData{Integration: Detail{
			Summary:   summary,
			Sources:   sources,
			Resources: resources,
			Error:     instance.Error,
		}},
	}
}

func (s *Service) candidates(target string, summaries []Summary) []Candidate {
	out := make([]Candidate, 0, len(summaries))
	for _, summary := range summaries {
		score := s.scorer.Score(target, summary.Name)
		if score > 0 && s.scorer.MeetsMinScore(score) {
			out = append(out, Candidate{ID: summary.ID, Name: summary.Name, Type: summary.Type, Score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].Name < out[j].Name
		}
		return out[i].Score > out[j].Score
	})
	if len(out) > maxCandidates {
		return out[:maxCandidates]
	}
	return out
}

func (s *Service) providerIndex() map[string]Provider {
	providers, err := s.source.Providers()
	if err != nil {
		return map[string]Provider{}
	}
	out := make(map[string]Provider, len(providers))
	for _, provider := range providers {
		out[provider.Key] = provider
	}
	return out
}

func summarize(instance Instance, providers map[string]Provider) Summary {
	typeID := strings.SplitN(instance.ProviderKey, "/", 2)[0]
	providerName := ""
	if provider, ok := providers[instance.ProviderKey]; ok {
		if provider.Type != "" {
			typeID = provider.Type
		}
		providerName = provider.Name
	}
	resourceIDs := make([]string, 0, len(instance.Resources))
	for _, resource := range instance.Resources {
		resourceIDs = append(resourceIDs, resource.ResourceID)
	}
	return Summary{
		ID:          instance.ID,
		Name:        instance.Name,
		Type:        typeID,
		Provider:    providerName,
		ProviderKey: instance.ProviderKey,
		Status:      instance.Status,
		Enabled:     instance.Enabled,
		Continuous:  instance.Continuous,
		UpdatedAt:   instance.UpdatedAt,
		ResourceIDs: resourceIDs,
	}
}

func scores(candidates []Candidate) []float64 {
	out := make([]float64, len(candidates))
	for i, candidate := range candidates {
		out[i] = candidate.Score
	}
	return out
}
