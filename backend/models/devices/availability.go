package devices

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParseReportedAvailability validates one Zigbee2MQTT per-device availability payload.
// It accepts the documented JSON object {"state":"online"} or {"state":"offline"} and
// exact legacy online/offline tokens (case-insensitive, surrounding whitespace ignored).
// It returns OnlineAvailability or OfflineAvailability, or UnknownAvailability with a
// bounded error for empty, malformed or unsupported input. It has no side effects.
func ParseReportedAvailability(payload []byte) (AvailabilityType, error) {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" {
		return UnknownAvailability, fmt.Errorf("availability payload is empty")
	}

	parseState := func(raw string) (AvailabilityType, bool) {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "online":
			return OnlineAvailability, true
		case "offline":
			return OfflineAvailability, true
		default:
			return UnknownAvailability, false
		}
	}

	// Zigbee2MQTT documents a JSON object; accept an exact legacy token only when the
	// payload is not JSON so arbitrary JSON strings cannot bypass object validation.
	if !strings.HasPrefix(trimmed, "{") {
		if state, ok := parseState(trimmed); ok {
			return state, nil
		}
		return UnknownAvailability, fmt.Errorf("unsupported availability payload")
	}

	var body struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(trimmed), &body); err != nil {
		return UnknownAvailability, fmt.Errorf("invalid availability JSON: %w", err)
	}
	state, ok := parseState(body.State)
	if !ok {
		return UnknownAvailability, fmt.Errorf("unsupported availability state")
	}
	return state, nil
}
