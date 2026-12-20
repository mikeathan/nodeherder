package meshmap

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func validResponse() string {
	return `{
		"status":"ok",
		"transaction":"tx-1",
		"data":{
			"type":"raw",
			"value":{
				"nodes":[
					{"ieeeAddr":"0x00124B0000000000","networkAddress":0,"type":"Coordinator","friendlyName":"Coordinator","model":"CC1352P_2","manufacturerName":"Texas Instruments","extra":"ignored"},
					{"ieeeAddr":"0x00124b0000000001","networkAddress":1234,"type":"Router","friendlyName":"  Hall   Light\u0007 ","model":"Bulb","manufacturerName":"Acme"},
					{"ieeeAddr":"0x00124b0000000002","networkAddress":4321,"type":"EndDevice","friendlyName":"Sensor","model":"","manufacturerName":""}
				],
				"links":[
					{"source":{"ieeeAddr":"0x00124B0000000000"},"target":{"ieeeAddr":"0x00124B0000000001"},"linkquality":142,"routes":[]},
					{"source":{"ieeeAddr":"0x00124b0000000001"},"target":{"ieeeAddr":"0x00124b0000000002"},"linkquality":50}
				]
			}
		}
	}`
}

func TestParseRawMapAcceptsValidAndNormalizes(t *testing.T) {
	envelope, err := decodeEnvelope([]byte(validResponse()))
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Status != "ok" || envelope.Transaction != "tx-1" {
		t.Fatalf("envelope = %+v", envelope)
	}
	got, err := parseRawMap(envelope.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 3 || len(got.Links) != 2 {
		t.Fatalf("map sizes = %d/%d", len(got.Nodes), len(got.Links))
	}
	if got.Nodes[0].ID != "0x00124b0000000000" || got.Nodes[0].Type != NodeTypeCoordinator || got.Nodes[0].NetworkAddress != 0 {
		t.Fatalf("coordinator = %+v", got.Nodes[0])
	}
	if got.Nodes[1].ID != "0x00124b0000000001" || got.Nodes[1].Type != NodeTypeRouter {
		t.Fatalf("router = %+v", got.Nodes[1])
	}
	if got.Nodes[1].FriendlyName != "Hall Light" {
		t.Fatalf("sanitized name = %q", got.Nodes[1].FriendlyName)
	}
	if got.Nodes[2].Type != NodeTypeEndDevice {
		t.Fatalf("end device type = %q", got.Nodes[2].Type)
	}
	if got.Links[0].Source != "0x00124b0000000000" || got.Links[0].Target != "0x00124b0000000001" || got.Links[0].LQI != 142 {
		t.Fatalf("link = %+v", got.Links[0])
	}
}

func TestParseRawMapRejectsInvalidResponses(t *testing.T) {
	base := `{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1,"type":"Router","friendlyName":"n"}],"links":[]}}}`
	cases := map[string]struct {
		payload string
		want    error
	}{
		"malformed json":          {`{`, ErrInvalidResponse},
		"missing status":          {`{"data":{}}`, ErrInvalidResponse},
		"unknown status":          {`{"status":"maybe"}`, ErrInvalidResponse},
		"missing data":            {`{"status":"ok"}`, ErrInvalidResponse},
		"missing map type":        {`{"status":"ok","data":{"value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`, ErrInvalidResponse},
		"empty map type":          {`{"status":"ok","data":{"type":"","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`, ErrInvalidResponse},
		"wrong map type":          {`{"status":"ok","data":{"type":"graphviz","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`, ErrInvalidResponse},
		"missing value":           {`{"status":"ok","data":{"type":"raw"}}`, ErrInvalidResponse},
		"empty nodes":             {`{"status":"ok","data":{"type":"raw","value":{"nodes":[],"links":[]}}}`, ErrInvalidResponse},
		"invalid node address":    {`{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"bad","networkAddress":1}],"links":[]}}}`, ErrInvalidResponse},
		"missing network address": {`{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001"}],"links":[]}}}`, ErrInvalidResponse},
		"network out of range":    {`{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":70000}],"links":[]}}}`, ErrInvalidResponse},
		"duplicate node":          {`{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1},{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`, ErrInvalidResponse},
		"data decodes to wrong":   {`{"status":"ok","data":[]}`, ErrInvalidResponse},
		"value decodes to wrong":  {`{"status":"ok","data":{"type":"raw","value":[]}}`, ErrInvalidResponse},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			envelope, err := decodeEnvelope([]byte(tc.payload))
			if err != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("decode error = %v, want %v", err, tc.want)
				}
				return
			}
			_, err = parseRawMap(envelope.Data)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("unexpected error = %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
	// Valid base still parses (guards the table fixture).
	envelope, err := decodeEnvelope([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseRawMap(envelope.Data); err != nil {
		t.Fatal(err)
	}
}

func TestDecodeEnvelopeBoundsAndRejectsOversize(t *testing.T) {
	oversized := []byte(strings.Repeat(" ", MaxResponseBytes+1))
	if _, err := decodeEnvelope(oversized); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("oversize error = %v", err)
	}
}

func TestParseRawMapNormalizesUnknownNodeType(t *testing.T) {
	envelope, err := decodeEnvelope([]byte(`{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1,"type":"GreenPower","friendlyName":"Sensor"}],"links":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseRawMap(envelope.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Nodes) != 1 || parsed.Nodes[0].Type != NodeTypeUnknown {
		t.Fatalf("unknown node type = %+v", parsed.Nodes)
	}
}

func TestParseRawMapOmitsUnusableLinks(t *testing.T) {
	payload := `{"status":"ok","data":{"type":"raw","value":{
		"nodes":[
			{"ieeeAddr":"0x0001","networkAddress":0,"type":"Coordinator"},
			{"ieeeAddr":"0x0002","networkAddress":1,"type":"Router"}
		],
		"links":[
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"},"linkquality":110},
			{"source":{"ieeeAddr":"0x0003"},"target":{"ieeeAddr":"0x0002"},"linkquality":90},
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0004"},"linkquality":80},
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0001"},"linkquality":70},
			{"source":{"ieeeAddr":"bad"},"target":{"ieeeAddr":"0x0002"},"linkquality":60},
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"},"linkquality":-1},
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"},"linkquality":256},
			{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"}}
		]
	}}}`
	envelope, err := decodeEnvelope([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseRawMap(envelope.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Nodes) != 2 || len(parsed.Links) != 1 {
		t.Fatalf("parsed nodes/links = %d/%d", len(parsed.Nodes), len(parsed.Links))
	}
	if parsed.Links[0].Source != "0x0001" || parsed.Links[0].Target != "0x0002" || parsed.Links[0].LQI != 110 {
		t.Fatalf("kept link = %+v", parsed.Links[0])
	}
	// A map whose only link references an omitted device still parses with an
	// empty, non-nil link array.
	onlyUnknown := `{"status":"ok","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[{"source":{"ieeeAddr":"0x0002"},"target":{"ieeeAddr":"0x0001"},"linkquality":1}]}}}`
	envelope, err = decodeEnvelope([]byte(onlyUnknown))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = parseRawMap(envelope.Data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Links == nil || len(parsed.Links) != 0 {
		t.Fatalf("only-unknown links = %#v", parsed.Links)
	}
}

func TestParseRawMapBoundsNodeAndLinkCounts(t *testing.T) {
	node := func(index int) string {
		return fmt.Sprintf(`{"ieeeAddr":"0x%016x","networkAddress":%d}`, index+1, index%65536)
	}
	nodeList := func(count int) string {
		items := make([]string, 0, count)
		for i := 0; i < count; i++ {
			items = append(items, node(i))
		}
		return strings.Join(items, ",")
	}
	parse := func(response string) (*Map, error) {
		t.Helper()
		envelope, err := decodeEnvelope([]byte(response))
		if err != nil {
			return nil, err
		}
		return parseRawMap(envelope.Data)
	}

	atNodes := `{"status":"ok","data":{"type":"raw","value":{"nodes":[` + nodeList(MaxNodes) + `],"links":[]}}}`
	parsed, err := parse(atNodes)
	if err != nil || len(parsed.Nodes) != MaxNodes {
		t.Fatalf("exact MaxNodes: len=%v err=%v", parsed, err)
	}
	overNodes := `{"status":"ok","data":{"type":"raw","value":{"nodes":[` + nodeList(MaxNodes+1) + `],"links":[]}}}`
	if _, err := parse(overNodes); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("too many nodes error = %v", err)
	}

	link := `{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"},"linkquality":1}`
	linkList := func(count int) string {
		return strings.TrimSuffix(strings.Repeat(link+",", count), ",")
	}
	nodes := `[{"ieeeAddr":"0x0001","networkAddress":1},{"ieeeAddr":"0x0002","networkAddress":2}]`
	atLinks := `{"status":"ok","data":{"type":"raw","value":{"nodes":` + nodes + `,"links":[` + linkList(MaxLinks) + `]}}}`
	parsed, err = parse(atLinks)
	if err != nil || len(parsed.Links) != MaxLinks {
		t.Fatalf("exact MaxLinks: len=%d err=%v", len(parsed.Links), err)
	}
	overLinks := `{"status":"ok","data":{"type":"raw","value":{"nodes":` + nodes + `,"links":[` + linkList(MaxLinks+1) + `]}}}`
	if _, err := parse(overLinks); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("too many links error = %v", err)
	}
}

func TestSanitizeTextBoundsAndStripsControls(t *testing.T) {
	got := sanitizeText("  a\nb\u0000c  ")
	if got != "a b c" {
		t.Fatalf("sanitize = %q", got)
	}
	long := sanitizeText(strings.Repeat("é", 200))
	if utf8.RuneCountInString(long) != maxTextRunes {
		t.Fatalf("long rune count = %d", utf8.RuneCountInString(long))
	}
}
