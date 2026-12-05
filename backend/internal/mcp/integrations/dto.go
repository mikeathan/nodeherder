package integrations

import (
	"time"

	model "node-herder/models/integrations"
)

// Summary is the MCP-safe view of one configured integration. It deliberately omits saved
// search inputs, credentials, operation state and run history.
type Summary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	Provider    string    `json:"provider,omitempty"`
	ProviderKey string    `json:"provider_key"`
	Status      string    `json:"status"`
	Enabled     bool      `json:"enabled"`
	Continuous  bool      `json:"continuous"`
	UpdatedAt   time.Time `json:"updated_at"`
	ResourceIDs []string  `json:"resource_ids,omitempty"`
}

// Detail adds the validated public resources and safe source references to a Summary.
type Detail struct {
	Summary
	Sources   []model.SourceReference `json:"sources,omitempty"`
	Resources []model.Resource        `json:"resources"`
	Error     *Failure                `json:"error,omitempty"`
}

// Candidate is one ambiguous integration match.
type Candidate struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Type  string  `json:"type"`
	Score float64 `json:"score"`
}

// ToolError is a bounded, transport-safe tool failure.
type ToolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Result is the shared tool/resource response envelope.
type Result struct {
	Status     string      `json:"status"`
	Data       any         `json:"data,omitempty"`
	Error      *ToolError  `json:"error,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
}

// ListData is the list_integrations success payload.
type ListData struct {
	Integrations []Summary `json:"integrations"`
}

// QueryData is the query_integration success payload.
type QueryData struct {
	Integration Detail `json:"integration"`
}

// Instance is the narrow read model the MCP adapter consumes. The composition root maps
// the integration runtime's sanitized DTOs onto it, so this package never imports the
// runtime (which would create a test/import cycle through the shared mocks).
type Instance struct {
	ID          string
	Name        string
	ProviderKey string
	Status      string
	Enabled     bool
	Continuous  bool
	UpdatedAt   time.Time
	Sources     []model.SourceReference
	Resources   []model.Resource
	Error       *Failure
}

// Failure is the bounded integration error exposed to MCP. The runtime Failure keeps
// hashes/retry metadata for its own recovery journal; those fields are not public.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Provider is the safe catalog subset used for display names and type filtering.
type Provider struct {
	Key  string
	Name string
	Type string
}

// Source is the read-only application boundary used by the MCP adapter. It intentionally
// exposes no refresh, save or delete methods.
type Source interface {
	Instances() ([]Instance, error)
	Providers() ([]Provider, error)
}
