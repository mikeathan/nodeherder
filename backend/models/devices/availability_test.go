package devices_test

import (
	"node-herder/models/devices"
	"testing"
)

func TestParseReportedAvailability(t *testing.T) {
	valid := []struct {
		name    string
		payload string
		want    devices.AvailabilityType
	}{
		{name: "documented online JSON", payload: `{"state":"online"}`, want: devices.OnlineAvailability},
		{name: "documented offline JSON", payload: `{"state":"offline"}`, want: devices.OfflineAvailability},
		{name: "JSON whitespace and case", payload: "  {\n \"state\" : \"ONLINE\" } \n", want: devices.OnlineAvailability},
		{name: "legacy online token", payload: "online", want: devices.OnlineAvailability},
		{name: "legacy offline token with whitespace", payload: "  Offline\n", want: devices.OfflineAvailability},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := devices.ParseReportedAvailability([]byte(tc.payload))
			if err != nil {
				t.Fatalf("ParseReportedAvailability(%q) error = %v", tc.payload, err)
			}
			if got != tc.want {
				t.Fatalf("ParseReportedAvailability(%q) = %q, want %q", tc.payload, got, tc.want)
			}
		})
	}

	invalid := []string{
		"",
		"   \n",
		"{}",
		`{"state":""}`,
		`{"state":"unknown"}`,
		`{"state":true}`,
		`{"state":1}`,
		`{"state":["online"]}`,
		`{"value":"online"}`,
		`"online"`,
		`["online"]`,
		`{"state":"online"`,
		"online now",
		"off",
		"ON",
		"null",
	}
	for _, payload := range invalid {
		t.Run("invalid "+payload, func(t *testing.T) {
			got, err := devices.ParseReportedAvailability([]byte(payload))
			if err == nil {
				t.Fatalf("ParseReportedAvailability(%q) = %q without error, want rejection", payload, got)
			}
			if got != devices.UnknownAvailability {
				t.Fatalf("ParseReportedAvailability(%q) state = %q, want unknown", payload, got)
			}
		})
	}
}
