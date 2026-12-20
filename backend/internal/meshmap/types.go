// Package meshmap parses and owns the in-memory Zigbee mesh network map
// requested from Zigbee2MQTT. It contains no transport or persistence code.
package meshmap

import "time"

// NodeType classifies a node reported in the Zigbee2MQTT raw network map.
type NodeType string

const (
	// NodeTypeCoordinator is the Zigbee coordinator.
	NodeTypeCoordinator NodeType = "coordinator"
	// NodeTypeRouter is a mains-powered routing device.
	NodeTypeRouter NodeType = "router"
	// NodeTypeEndDevice is an end device that does not route.
	NodeTypeEndDevice NodeType = "end_device"
	// NodeTypeUnknown is an unrecognized Zigbee2MQTT node type.
	NodeTypeUnknown NodeType = "unknown"
)

// Node is one validated, bounded map node. All string fields are sanitized and
// bounded; ID is the lowercase IEEE address matching the device identifier.
type Node struct {
	ID             string   `json:"id"`
	NetworkAddress int      `json:"networkAddress"`
	Type           NodeType `json:"type"`
	FriendlyName   string   `json:"friendlyName"`
	Model          string   `json:"model"`
	Manufacturer   string   `json:"manufacturer"`
}

// Link is one validated mesh adjacency with a bounded LQI value (0-255).
type Link struct {
	Source string `json:"source"`
	Target string `json:"target"`
	LQI    int    `json:"lqi"`
}

// Map is an immutable validated network map snapshot.
type Map struct {
	Nodes []Node `json:"nodes"`
	Links []Link `json:"links"`
}

// Status is the current map request state exposed to authenticated clients.
type Status string

const (
	// StatusIdle means no map has been requested and no request failed.
	StatusIdle Status = "idle"
	// StatusRequesting means one map request is waiting for a response.
	StatusRequesting Status = "requesting"
	// StatusReady means the latest map request succeeded.
	StatusReady Status = "ready"
	// StatusFailed means the latest request failed or timed out; an earlier map
	// may still be present.
	StatusFailed Status = "failed"
)

// Bounded error categories returned by the API and retained in State.Error.
// They never contain raw provider or payload text.
const (
	ErrorTimeout          = "timeout"
	ErrorMQTTUnavailable  = "mqtt_unavailable"
	ErrorInvalidResponse  = "invalid_response"
	ErrorResponseTooLarge = "response_too_large"
	ErrorBridgeRejected   = "zigbee2mqtt_rejected"
)

// State is the public, validated map state returned by HTTP/WS and stored as
// the latest runtime view. Map, RequestedAt and UpdatedAt are omitted when
// absent; Error is omitted when the latest request succeeded or is pending.
type State struct {
	Status      Status     `json:"status"`
	Map         *Map       `json:"map,omitempty"`
	RequestedAt *time.Time `json:"requestedAt,omitempty"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	Error       string     `json:"error,omitempty"`
}
