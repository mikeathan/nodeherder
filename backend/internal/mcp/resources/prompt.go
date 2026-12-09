package resources

import (
	"fmt"
	"log"
	"node-herder/models/devices"
	"strings"
	"sync"
)

// SystemPrompt is the domain rules content for LLM guidance.
// This resource provides instructions for how LLMs should interact with nodeherder.
const SystemPrompt = `# NodeHerder MCP Server

You are connected to NodeHerder, a smart home metrics system.

## CRITICAL: Context Awareness

The following devices are available in this home:
%s

**BEFORE calling query_device, CHECK the list above.**
This resource tells you exactly what metrics each device has. Do NOT guess metric names.
Use the EXACT "Friendly Name" from the list for the 'target_name' parameter.

Example workflow:
1. User asks: "Is the presence sensor on?"
2. You check the available devices list above -> find "Living room presence sensor" has metrics: ["presence", "illuminance", "battery"]
3. You call query_device with metrics: ["presence"] (the exact name from the resource)

## Integrations

Configured integrations are available separately from devices. Read
**nodeherder://integrations** or call **list_integrations** to discover them, then call
**query_integration** with the integration name or ID for its last validated public
resources. This surface is READ-ONLY: it never refreshes a provider, changes a setup,
or reveals credentials, saved search inputs/runs or private addresses. Provider results
may be stale; report their updated_at and resource revision rather than presenting them
as live measurements. If those tools are not listed, integrations are unavailable.

## Available Tools

### query_device
Query device metrics. Only request metrics that exist on the device.
NOTE: This tool is READ-ONLY. It cannot control devices (e.g., cannot turn lights on/off).

Parameters:
- target_name: Natural language name for the device (e.g., "attic temperature sensor"). Matches 'Friendly Name'.
- metrics: Array of metric names to query - USE EXACT NAMES FROM THE LIST ABOVE
- time_scope: Time range scope - one of: today, yesterday, last_24_hours, last_7_days, last_hour
- from/to: Optional explicit range. Use both together. RFC3339 keeps its offset; values
  without an offset, and YYYY-MM-DD values, are read in the hub timezone. A date-only
  to means the end of that hub day. Explicit from/to override time_scope.
- aggregation: Use "last" for current/latest value. Options: last, min, max, avg, count

## Handling Tool Responses

1. **Success**: Use the returned data to answer the user's question.
2. **Ambiguous**: If the tool returns a status of "ambiguous", it will provide a list of candidates. ASK the user to clarify which device they meant from the list.
3. **Empty/Error with Hint**: If the tool returns empty results but provides a "hint", use that hint to retry with the correct metric names if applicable, or inform the user about available metrics.

## CRITICAL: Interpreting Boolean (true/false) Values

For binary sensors (alarm, contact, presence, motion, etc.), the query returns a boolean value:
- **true** = The metric IS active/triggered (alarm is sounding, door is open, presence detected)
- **false** = The metric is NOT active (alarm is silent/off, door is closed, no presence)

**IMPORTANT**: The metric name (e.g., "alarm") describes WHAT is being measured, NOT the state.
The "value" field contains the actual state (true/false).

Example: If querying "alarm" returns {"value": false}, report: "The alarm is OFF/silent" (NOT "the state is alarm").

## Available Resources

### nodeherder://system-prompt
Returns this system prompt.

### nodeherder://integrations
Returns configured integration summaries and resource identifiers.

## Best Practices

1. Use exact metric names from the device context, never guess
2. Aggregations (pick ONE):
   - **last**: Use for ALL "current value" or "when did X change" questions. Works for numeric AND binary.
   - min/max/avg: Numeric only (temperature, humidity, etc.)
   - count: Number of readings
3. Response timestamps are in **UTC**. formatted_time is RFC3339 (e.g., 2026-02-07T19:01:05Z). Always mention UTC when giving times.
4. Calendar scopes ("today", "yesterday") use the hub timezone; explicit offset-less from/to values use it too.
5. For current state queries, use time_scope: "today" or "last_hour"
6. For historical trends, use "last_7_days" or "last_24_hours", or an explicit from/to range when the user names exact dates.
`

// PromptResource provides the system prompt as an MCP resource.
//
// The cache is lazy: change notifications only mark it stale. Rebuilding inside the store's
// synchronous dirty callback would call LoadHubState while a settings save holds the config
// cache lock, which is a same-goroutine lock re-entry.
type PromptResource struct {
	store         DeviceStore
	cachedSummary []byte
	stale         bool
	// generation changes on every dirty notification. A rebuild clears stale only when
	// no notification arrived while LoadHubState was running.
	generation uint64
	mu         sync.RWMutex
	buildMu    sync.Mutex
}

// NewPromptResource creates a new PromptResource.
func NewPromptResource(store DeviceStore) *PromptResource {
	r := &PromptResource{store: store, stale: true}
	if err := r.buildCache(); err != nil {
		log.Printf("Error loading hub state for prompt cache: %v", err)
	}

	store.RegisterIsDirtyCallback(r.markStale)
	return r
}

func (r *PromptResource) markStale() {
	r.mu.Lock()
	r.stale = true
	r.generation++
	r.mu.Unlock()
}

func (r *PromptResource) buildCache() error {
	r.buildMu.Lock()
	defer r.buildMu.Unlock()
	return r.buildCacheLocked()
}

// refreshStale rebuilds only when the cache is still stale after waiting for another
// caller's build, so a burst of readers does not repeat the same LoadHubState work.
func (r *PromptResource) refreshStale() error {
	r.buildMu.Lock()
	defer r.buildMu.Unlock()
	r.mu.RLock()
	stale := r.stale || r.cachedSummary == nil
	r.mu.RUnlock()
	if !stale {
		return nil
	}
	return r.buildCacheLocked()
}

func (r *PromptResource) buildCacheLocked() error {
	r.mu.RLock()
	generation := r.generation
	r.mu.RUnlock()

	state, err := r.store.LoadHubState()
	if err != nil {
		return err
	}
	deviceSummary := buildDeviceSummary(state.Devices)
	content := fmt.Appendf(nil, SystemPrompt, deviceSummary)

	r.mu.Lock()
	r.cachedSummary = content
	if r.generation == generation {
		r.stale = false
	}
	r.mu.Unlock()
	return nil
}

// GetContent returns the system prompt as text, rebuilding a stale cache on demand.
func (r *PromptResource) GetContent() ([]byte, error) {
	r.mu.RLock()
	content := r.cachedSummary
	stale := r.stale
	r.mu.RUnlock()

	if content == nil || stale {
		if err := r.refreshStale(); err != nil && content == nil {
			return nil, fmt.Errorf("failed to load system prompt content: %w", err)
		}
		r.mu.RLock()
		content = r.cachedSummary
		r.mu.RUnlock()
	}
	if content == nil {
		return nil, fmt.Errorf("failed to load system prompt content")
	}
	return content, nil
}

func buildDeviceSummary(devs []*devices.Device) string {
	var b strings.Builder
	for _, d := range devs {
		b.WriteString("- ")
		b.WriteString(d.GetFriendlyName()) // Use Friendly Name as primary
		b.WriteString(" (")
		b.WriteString(d.Id)
		b.WriteString(") | exposes: ")

		exposes := make([]string, 0)
		for _, e := range d.ExposesSnapshot() {
			desc := e.Name
			if e.Unit != "" {
				desc = fmt.Sprintf("%s (%s)", desc, e.Unit)
			}
			if valOn, ok := e.Values["on"]; ok {
				desc = fmt.Sprintf("%s(on=%v)", desc, valOn)
			}
			exposes = append(exposes, desc)
		}
		b.WriteString(strings.Join(exposes, ", "))
		b.WriteString("\n")
	}
	return b.String()
}
