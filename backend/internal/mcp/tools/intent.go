package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"node-herder/internal/mcp/intent"
	"node-herder/internal/mcp/protocol"
	"node-herder/internal/mcp/resolver"
	"node-herder/internal/metrics/query"
	metrics "node-herder/internal/metrics/services"
	"node-herder/models/devices"
	"strings"
	"time"
)

type DeviceLookup interface {
	FindDeviceByIds(ids []string) ([]*devices.Device, error)
}

type IntentHandler struct {
	resolver     *resolver.Resolver
	querier      *metrics.QueryService
	deviceLookup DeviceLookup
	timezone     TimezoneProvider
}

// TimezoneProvider returns the hub timezone for calendar scopes and offset-less
// explicit ranges. Reading it per request lets a settings change apply live.
type TimezoneProvider func() *time.Location

// IntentHandlerOption configures optional handler dependencies.
type IntentHandlerOption func(*IntentHandler)

// WithTimezone supplies the hub timezone. The default is UTC so unit tests and
// callers that do not wire settings keep the previous behaviour.
func WithTimezone(provider TimezoneProvider) IntentHandlerOption {
	return func(h *IntentHandler) {
		if provider != nil {
			h.timezone = provider
		}
	}
}

func NewIntentHandler(resolver *resolver.Resolver, querier *metrics.QueryService, deviceLookup DeviceLookup, opts ...IntentHandlerOption) *IntentHandler {
	handler := &IntentHandler{
		resolver:     resolver,
		querier:      querier,
		deviceLookup: deviceLookup,
		timezone:     func() *time.Location { return time.UTC },
	}
	for _, opt := range opts {
		opt(handler)
	}
	return handler
}

func (h *IntentHandler) Handle(ctx context.Context, args json.RawMessage) *protocol.ToolResponse {
	// Parse intent
	i, err := intent.Parse(args)
	if err != nil {
		return protocol.NewErrorResponse("parse_error", err.Error())
	}

	// Validate intent
	if err := intent.Validate(i, nil); err != nil {
		return protocol.NewErrorResponse("validation_error", err.Error())
	}

	// Reject a malformed explicit range before device resolution: the caller must
	// never pay for a lookup (or receive candidates) for a range it must fix.
	translateOptions := intent.DefaultTranslateOptions
	if h.timezone != nil {
		translateOptions.Timezone = h.timezone()
	}
	if strings.TrimSpace(i.From) != "" || strings.TrimSpace(i.To) != "" {
		if _, _, err := intent.ParseRange(i.From, i.To, translateOptions.Timezone); err != nil {
			return protocol.NewErrorResponse("validation_error", err.Error())
		}
	}

	// Resolve device
	deviceID, candidates, err := h.resolver.Resolve(i.TargetName)
	if err != nil {
		if _, ok := err.(*resolver.AmbiguousDeviceError); ok {
			return protocol.NewAmbiguousResponse(convertCandidates(candidates))
		}
		return protocol.NewErrorResponse("resolution_error", err.Error())
	}

	// Translate intent to query.
	req, err := intent.Translate(i, deviceID, translateOptions)
	if err != nil {
		return protocol.NewErrorResponse("validation_error", err.Error())
	}

	// Execute query
	result, err := h.querier.Query(ctx, *req)
	if err != nil {
		return protocol.NewErrorResponse("query_error", err.Error())
	}

	resp := protocol.NewSuccessResponse(result)

	// Add hint if results are empty
	if h.isResultEmpty(result) && h.deviceLookup != nil {
		resp.Hint = h.buildMetricsHint(deviceID)
	}

	return resp
}

func (h *IntentHandler) isResultEmpty(result *[]query.MetricsQueryResponse) bool {
	if result == nil || len(*result) == 0 {
		return true
	}
	for _, r := range *result {
		if len(r.Values) > 0 {
			return false
		}
	}
	return true
}

func (h *IntentHandler) buildMetricsHint(deviceID string) string {
	devices, err := h.deviceLookup.FindDeviceByIds([]string{deviceID})
	if err != nil || len(devices) == 0 {
		return ""
	}

	var metrics []string
	for _, name := range devices[0].ExposeNames() {
		metrics = append(metrics, name)
	}

	if len(metrics) == 0 {
		return ""
	}

	return fmt.Sprintf("Available metrics for this device: %v", metrics)
}

func convertCandidates(candidates []resolver.Candidate) []protocol.Candidate {
	result := make([]protocol.Candidate, len(candidates))
	for i, c := range candidates {
		result[i] = protocol.Candidate{
			DeviceID: c.DeviceID,
			Name:     c.Name,
			Score:    c.Score,
		}
	}
	return result
}
