package meshmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxResponseBytes bounds one raw network-map MQTT response.
	MaxResponseBytes = 2 << 20
	// MaxNodes bounds accepted node records in one response.
	MaxNodes = 500
	// MaxLinks bounds accepted link records in one response.
	MaxLinks = 5000
	// maxTextRunes bounds public strings copied into a map snapshot.
	maxTextRunes = 128
)

var (
	// ErrInvalidResponse reports a malformed or schema-invalid map response.
	ErrInvalidResponse = errors.New("invalid zigbee network map response")
	// ErrResponseTooLarge reports a response exceeding MaxResponseBytes.
	ErrResponseTooLarge = errors.New("zigbee network map response too large")
	// ErrBridgeRejected reports a Zigbee2MQTT status=error response.
	ErrBridgeRejected = errors.New("zigbee2mqtt rejected network map request")
)

var ieeeAddressPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{1,16}$`)

type rawNode struct {
	IeeeAddr         string `json:"ieeeAddr"`
	NetworkAddress   *int   `json:"networkAddress"`
	Type             string `json:"type"`
	FriendlyName     string `json:"friendlyName"`
	Model            string `json:"model"`
	ManufacturerName string `json:"manufacturerName"`
}

type rawEndpoint struct {
	IeeeAddr string `json:"ieeeAddr"`
}

type rawLink struct {
	Source      rawEndpoint `json:"source"`
	Target      rawEndpoint `json:"target"`
	LinkQuality *int        `json:"linkquality"`
}

type rawMapValue struct {
	Nodes []rawNode `json:"nodes"`
	Links []rawLink `json:"links"`
}

type rawResponseData struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

type responseEnvelope struct {
	Status      string          `json:"status"`
	Error       string          `json:"error"`
	Transaction string          `json:"transaction"`
	Data        json.RawMessage `json:"data"`
}

func invalidResponse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidResponse, fmt.Sprintf(format, args...))
}

// decodeEnvelope checks the response size and decodes the Zigbee2MQTT bridge
// envelope while preserving the raw data for map-specific parsing. Unknown
// extra fields are deliberately tolerated for cross-version compatibility.
func decodeEnvelope(payload []byte) (responseEnvelope, error) {
	if len(payload) > MaxResponseBytes {
		return responseEnvelope{}, ErrResponseTooLarge
	}
	var envelope responseEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return responseEnvelope{}, invalidResponse("malformed json")
	}
	if envelope.Status != "ok" && envelope.Status != "error" {
		return responseEnvelope{}, invalidResponse("invalid response status")
	}
	return envelope, nil
}

// parseRawMap validates the successful response data and converts it into the
// bounded public map snapshot. It never returns raw input text in errors.
func parseRawMap(data json.RawMessage) (*Map, error) {
	if len(data) == 0 {
		return nil, invalidResponse("missing response data")
	}
	var decoded rawResponseData
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, invalidResponse("malformed response data")
	}
	if decoded.Type != "raw" {
		return nil, invalidResponse("unsupported or missing map type")
	}
	if len(decoded.Value) == 0 {
		return nil, invalidResponse("missing map value")
	}
	var raw rawMapValue
	if err := json.Unmarshal(decoded.Value, &raw); err != nil {
		return nil, invalidResponse("malformed map value")
	}
	if len(raw.Nodes) == 0 {
		return nil, invalidResponse("empty node list")
	}
	if len(raw.Nodes) > MaxNodes {
		return nil, invalidResponse("too many nodes")
	}
	if len(raw.Links) > MaxLinks {
		return nil, invalidResponse("too many links")
	}

	nodes := make([]Node, 0, len(raw.Nodes))
	seen := make(map[string]struct{}, len(raw.Nodes))
	for index := range raw.Nodes {
		node, err := parseNode(raw.Nodes[index])
		if err != nil {
			return nil, err
		}
		if _, exists := seen[node.ID]; exists {
			return nil, invalidResponse("duplicate node %d", index)
		}
		seen[node.ID] = struct{}{}
		nodes = append(nodes, node)
	}

	links := make([]Link, 0, len(raw.Links))
	for index := range raw.Links {
		link, keep := parseLink(raw.Links[index], seen)
		if !keep {
			continue
		}
		links = append(links, link)
	}
	return &Map{Nodes: nodes, Links: links}, nil
}

func normalizeAddress(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if !ieeeAddressPattern.MatchString(value) {
		return "", false
	}
	return strings.ToLower(value), true
}

func parseNode(raw rawNode) (Node, error) {
	id, ok := normalizeAddress(raw.IeeeAddr)
	if !ok {
		return Node{}, invalidResponse("invalid node address")
	}
	if raw.NetworkAddress == nil || *raw.NetworkAddress < 0 || *raw.NetworkAddress > 65535 {
		return Node{}, invalidResponse("invalid node network address")
	}
	return Node{
		ID:             id,
		NetworkAddress: *raw.NetworkAddress,
		Type:           normalizeNodeType(raw.Type),
		FriendlyName:   sanitizeText(raw.FriendlyName),
		Model:          sanitizeText(raw.Model),
		Manufacturer:   sanitizeText(raw.ManufacturerName),
	}, nil
}

// parseLink keeps only complete active links whose endpoints are both
// validated nodes. Real Zigbee2MQTT scans can include links to omitted devices
// (disabled, GreenPower, removed or unresolved addresses); omitting those links
// preserves the rest of the map instead of rejecting the whole topology.
func parseLink(raw rawLink, nodes map[string]struct{}) (Link, bool) {
	source, sourceOK := normalizeAddress(raw.Source.IeeeAddr)
	target, targetOK := normalizeAddress(raw.Target.IeeeAddr)
	if !sourceOK || !targetOK || source == target {
		return Link{}, false
	}
	if _, ok := nodes[source]; !ok {
		return Link{}, false
	}
	if _, ok := nodes[target]; !ok {
		return Link{}, false
	}
	if raw.LinkQuality == nil || *raw.LinkQuality < 0 || *raw.LinkQuality > 255 {
		return Link{}, false
	}
	return Link{Source: source, Target: target, LQI: *raw.LinkQuality}, true
}

func normalizeNodeType(value string) NodeType {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "coordinator":
		return NodeTypeCoordinator
	case "router":
		return NodeTypeRouter
	case "enddevice", "end_device":
		return NodeTypeEndDevice
	default:
		return NodeTypeUnknown
	}
}

// sanitizeText trims, removes control characters and bounds display text to
// maxTextRunes runes so a bridge payload cannot produce oversized UI records.
func sanitizeText(value string) string {
	if value == "" {
		return ""
	}
	mapped := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
	fields := strings.Fields(mapped)
	normalized := strings.Join(fields, " ")
	if utf8.RuneCountInString(normalized) <= maxTextRunes {
		return normalized
	}
	runes := []rune(normalized)
	return string(runes[:maxTextRunes])
}

func responseErrorCategory(err error) string {
	switch {
	case errors.Is(err, ErrResponseTooLarge):
		return ErrorResponseTooLarge
	case errors.Is(err, ErrBridgeRejected):
		return ErrorBridgeRejected
	default:
		return ErrorInvalidResponse
	}
}
