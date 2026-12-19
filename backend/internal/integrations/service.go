package integrations

// Composes the integration runtime with the shipped capability implementations.

import (
	"context"
	"encoding/json"

	defaults "node-herder/configs/integrations"
	"node-herder/internal/integrations/capabilities"
	"node-herder/internal/integrations/capabilities/airquality"
	"node-herder/internal/integrations/capabilities/alerts"
	"node-herder/internal/integrations/capabilities/fuel"
	"node-herder/internal/integrations/capabilities/observation"
	"node-herder/internal/integrations/capabilities/waste"
	"node-herder/internal/integrations/capabilities/weather"
	"node-herder/internal/integrations/definitions"
	"node-herder/internal/integrations/runtime"
	model "node-herder/models/integrations"
)

// Service is the application-facing integration runtime. Composition here installs supported
// capabilities; runtime and its coordinator have no dependency on concrete capability packages.
type Service = runtime.Service

// PublicationEvent describes one committed non-local snapshot publication for consumers such as
// automation evaluation. It is an alias of the runtime event so adapters need no conversion
// wrapper at the composition root.
type PublicationEvent = runtime.PublicationEvent

// SignalConfigChange reports a committed integration instance or definition change that can
// affect automation integration-signal references.
type SignalConfigChange = runtime.SignalConfigChange

// SignalCatalogDTO is the sanitized authenticated editor view of configured integration signals.
type SignalCatalogDTO = runtime.SignalCatalogDTO

// SignalInstanceDTO is one configured integration entry in the automation signal catalog.
type SignalInstanceDTO = runtime.SignalInstanceDTO

// SignalDTO is one capability-owned signal descriptor and optional projected value in the catalog.
type SignalDTO = runtime.SignalDTO

// Options injects repositories, HTTP and clock; nil Capabilities installs the shipped adapters.
type Options = runtime.Options

// NewService composes shipped capabilities unless callers explicitly supply their own registry.
// Runtime takes lifecycle ownership of its repository/client and performs no startup provider I/O.
func NewService(ctx context.Context, options Options) (*Service, error) {
	if options.Shipped == nil {
		options.Shipped = defaults.Files
	}
	if options.Capabilities == nil {
		registry, err := shippedCapabilities()
		if err != nil {
			return nil, err
		}
		options.Capabilities = registry
	}
	// The local provider ships with the binary rather than as a document, so it is registered here
	// — the composition root — which is the only place that knows the shipped capability set. An
	// installation that has not added it still sees it in the catalog, which is what makes it
	// addable at all.
	if len(options.LocalDefinitions) == 0 {
		options.LocalDefinitions = []model.Definition{observation.Definition()}
	}
	return runtime.NewService(ctx, options)
}

// DegradedService provides readable availability when private startup storage cannot open.
func DegradedService(code string) *Service { return runtime.DegradedService(code) }

// CompileYAML validates host YAML against the shipped capabilities without activating it.
func CompileYAML(source string) (*definitions.Compiled, error) {
	registry, err := shippedCapabilities()
	if err != nil {
		return nil, err
	}
	return definitions.NewCompiler(registry).CompileYAML(source)
}

// CompileDocument validates editor JSON with the same shipped capability and YAML rules.
func CompileDocument(raw json.RawMessage) (*definitions.Compiled, error) {
	registry, err := shippedCapabilities()
	if err != nil {
		return nil, err
	}
	return definitions.NewCompiler(registry).CompileDocument(raw)
}

// shippedCapabilities is the single registration point used by runtime and standalone editors.
func shippedCapabilities() (*capabilities.Registry, error) {
	return capabilities.NewRegistry(waste.Adapter{}, weather.Adapter{}, airquality.Adapter{}, alerts.Adapter{}, fuel.Adapter{}, observation.Adapter{})
}
