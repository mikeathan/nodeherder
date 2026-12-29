package devices_test

import (
	"encoding/json"
	"node-herder/models/devices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMergeFirmwareReportMergesPartialFieldsAndBounds(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	device := devices.NewDevice("0xfw")

	summary, changed := device.MergeFirmwareReport(map[string]any{
		"state":             "available",
		"installed_version": "2.3.093",
		"latest_version":    float64(2),
		"progress":          55.0,
		"remaining":         30.0,
	}, at)
	if !changed || summary == nil {
		t.Fatalf("first report changed=%v summary=%v", changed, summary)
	}
	if summary.State != devices.FirmwareStateAvailable || summary.InstalledVersion != "2.3.093" ||
		summary.LatestVersion != "2" || summary.Progress != nil || summary.RemainingSeconds != nil {
		t.Fatalf("unexpected available summary: %+v", summary)
	}
	if summary.ReportReceivedAt != "2026-12-29T10:00:00Z" {
		t.Fatalf("report timestamp = %q", summary.ReportReceivedAt)
	}

	later := at.Add(time.Minute)
	summary, changed = device.MergeFirmwareReport(map[string]any{
		"state":     "updating",
		"progress":  13.37,
		"remaining": 219.0,
	}, later)
	if !changed || summary.State != devices.FirmwareStateUpdating ||
		summary.Progress == nil || *summary.Progress != 13.37 ||
		summary.RemainingSeconds == nil || *summary.RemainingSeconds != 219 {
		t.Fatalf("updating summary = %+v", summary)
	}
	if summary.InstalledVersion != "2.3.093" || summary.ReportReceivedAt != "2026-12-29T10:01:00Z" {
		t.Fatalf("partial report lost fields: %+v", summary)
	}

	// Identical report is not a change and does not move the timestamp.
	summary, changed = device.MergeFirmwareReport(map[string]any{"progress": 13.37}, later.Add(time.Minute))
	if changed || summary.ReportReceivedAt != "2026-12-29T10:01:00Z" {
		t.Fatalf("identical report changed=%v summary=%+v", changed, summary)
	}

	// Leaving updating clears progress/remaining even when sent alongside the state.
	summary, changed = device.MergeFirmwareReport(map[string]any{
		"state":     "idle",
		"progress":  99.0,
		"remaining": 5.0,
	}, later.Add(2*time.Minute))
	if !changed || summary.State != devices.FirmwareStateIdle || summary.Progress != nil || summary.RemainingSeconds != nil {
		t.Fatalf("idle summary = %+v", summary)
	}
	if summary.InstalledVersion != "2.3.093" {
		t.Fatalf("idle report lost version: %+v", summary)
	}

	for _, raw := range []any{
		nil,
		"not-an-object",
		float64(3),
		map[string]any{},
		map[string]any{"state": float64(1), "progress": "half"},
		map[string]any{"installed_version": strings.Repeat("x", devices.MaxFirmwareVersionRunes+1)},
		map[string]any{"latest_version": "bad\nversion"},
	} {
		before, _ := json.Marshal(device)
		summary, changed := device.MergeFirmwareReport(raw, later)
		after, _ := json.Marshal(device)
		if changed {
			t.Fatalf("malformed report changed summary: %#v -> %+v", raw, summary)
		}
		if string(before) != string(after) {
			t.Fatalf("malformed report mutated state: %#v", raw)
		}
	}

	// Out-of-range progress/remaining are ignored while the valid state still applies.
	summary, changed = device.MergeFirmwareReport(map[string]any{
		"state": "updating", "progress": 101.0, "remaining": -1.0,
	}, later.Add(2*time.Minute))
	if !changed || summary.State != devices.FirmwareStateUpdating || summary.Progress != nil || summary.RemainingSeconds != nil {
		t.Fatalf("out-of-range updating summary = %+v", summary)
	}
	summary, changed = device.MergeFirmwareReport(map[string]any{"state": "idle"}, later.Add(3*time.Minute))
	if !changed || summary.State != devices.FirmwareStateIdle {
		t.Fatalf("idle reset summary = %+v", summary)
	}

	// Unknown future state is neutral rather than implying availability.
	summary, changed = device.MergeFirmwareReport(map[string]any{"state": "mystery"}, later.Add(3*time.Minute))
	if !changed || summary.State != devices.FirmwareStateUnknown {
		t.Fatalf("unknown state summary = %+v changed=%v", summary, changed)
	}
}

func TestFirmwareBridgeMetadataAndCheckSanitization(t *testing.T) {
	device := devices.NewDevice("0xmeta")
	summary, changed := device.ApplyBridgeFirmware(true, "  IKEA\n", " TRADFRI\x00 bulb ")
	if !changed || summary.Version != devices.FirmwareSchemaVersion || summary.State != devices.FirmwareStateUnknown ||
		!summary.OTASupported || summary.Manufacturer != "IKEA" || summary.Model != "TRADFRI bulb" {
		t.Fatalf("bridge metadata = %+v changed=%v", summary, changed)
	}
	if _, changed := device.ApplyBridgeFirmware(true, "IKEA", "TRADFRI bulb"); changed {
		t.Fatal("identical bridge metadata reported a change")
	}
	if summary, changed := device.ApplyBridgeFirmware(false, "", ""); !changed || summary.OTASupported {
		t.Fatalf("ota flag update failed: %+v changed=%v", summary, changed)
	}

	available := true
	checkedAt := "2026-12-29T10:05:00Z"
	check, changed := device.SetFirmwareCheck(devices.FirmwareCheck{
		Status:          devices.FirmwareCheckStatusIdle,
		CheckedAt:       checkedAt,
		UpdateAvailable: &available,
		Downgrade:       true,
		Source:          strings.Repeat("s", devices.MaxFirmwareSourceRunes+20) + "\nline",
		ReleaseNotes:    strings.Repeat("n", devices.MaxFirmwareReleaseNotesRunes+20),
	})
	if !changed || check.Check == nil || check.Check.UpdateAvailable == nil || !*check.Check.UpdateAvailable || !check.Check.Downgrade {
		t.Fatalf("check summary = %+v changed=%v", check, changed)
	}
	if utf8.RuneCountInString(check.Check.Source) != devices.MaxFirmwareSourceRunes || strings.ContainsAny(check.Check.Source, "\r\n") {
		t.Fatalf("source not bounded single-line: %q", check.Check.Source)
	}
	if utf8.RuneCountInString(check.Check.ReleaseNotes) != devices.MaxFirmwareReleaseNotesRunes {
		t.Fatalf("release notes not bounded: %d", utf8.RuneCountInString(check.Check.ReleaseNotes))
	}
	if _, changed := device.SetFirmwareCheck(*check.Check); changed {
		t.Fatal("identical check reported a change")
	}

	failed, changed := device.SetFirmwareCheck(devices.FirmwareCheck{
		Status:          devices.FirmwareCheckStatusFailed,
		CheckedAt:       checkedAt,
		UpdateAvailable: &available,
		Source:          "https://example.test/a",
		ReleaseNotes:    "stale",
		Error:           devices.FirmwareCheckErrorTimeout,
	})
	if !changed || failed.Check == nil || failed.Check.Status != devices.FirmwareCheckStatusFailed ||
		failed.Check.Error != devices.FirmwareCheckErrorTimeout || failed.Check.UpdateAvailable != nil ||
		failed.Check.Source != "" || failed.Check.ReleaseNotes != "" {
		t.Fatalf("failed check = %+v", failed)
	}

	// Checking is transient only: storing it must collapse to idle without result metadata.
	checking, _ := device.SetFirmwareCheck(devices.FirmwareCheck{Status: devices.FirmwareCheckStatusChecking})
	if checking.Check == nil || checking.Check.Status != devices.FirmwareCheckStatusIdle {
		t.Fatalf("checking persisted as %+v", checking.Check)
	}
	transient := device.GetFirmware().Checking()
	if transient == nil || transient.Check == nil || transient.Check.Status != devices.FirmwareCheckStatusChecking {
		t.Fatalf("transient checking copy = %+v", transient)
	}
	if device.GetFirmware().Check.Status == devices.FirmwareCheckStatusChecking {
		t.Fatal("Checking mutated the device summary")
	}
}

func TestDeviceFirmwareJSONRoundTripAndConcurrency(t *testing.T) {
	device := devices.NewDevice("0xround")
	device.SetFriendlyName("Round trip")
	device.Exposes["state"] = devices.NewEntity("state")
	device.ApplyBridgeFirmware(true, "Acme", "Bulb")
	available := true
	device.SetFirmwareCheck(devices.FirmwareCheck{
		Status: devices.FirmwareCheckStatusIdle, CheckedAt: "2026-12-29T10:05:00Z", UpdateAvailable: &available,
	})
	_, _ = device.MergeFirmwareReport(map[string]any{"state": "available", "installed_version": "1.0", "latest_version": "1.1"},
		time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))

	payload, err := json.Marshal(device)
	if err != nil {
		t.Fatal(err)
	}
	var decoded devices.Device
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	got := decoded.GetFirmware()
	if got == nil || got.State != devices.FirmwareStateAvailable || got.InstalledVersion != "1.0" ||
		got.Check == nil || got.Check.UpdateAvailable == nil || !*got.Check.UpdateAvailable {
		t.Fatalf("round-trip firmware = %+v", got)
	}

	// Old records without firmware remain valid and omit the field.
	legacy := `{"id":"0xold","friendly_name":"Old","connection_type":"mqtt","exposes":{}}`
	var old devices.Device
	if err := json.Unmarshal([]byte(legacy), &old); err != nil {
		t.Fatal(err)
	}
	if old.GetFirmware() != nil {
		t.Fatal("legacy device fabricated firmware")
	}
	out, err := json.Marshal(&old)
	if err != nil || strings.Contains(string(out), `"firmware"`) {
		t.Fatalf("legacy JSON = %s err=%v", out, err)
	}

	// Update packages carry firmware optionally; nil stays omitted.
	pkg := devices.NewUpdatePackage("0xround")
	pkg.Firmware = got.Clone()
	body, err := json.Marshal(pkg)
	if err != nil || !strings.Contains(string(body), `"firmware"`) {
		t.Fatalf("update package = %s err=%v", body, err)
	}
	plain := devices.NewUpdatePackage("0xround")
	body, _ = json.Marshal(plain)
	if strings.Contains(string(body), `"firmware"`) {
		t.Fatalf("empty update package included firmware: %s", body)
	}

	// Concurrent readers/writers and JSON marshaling are race-free.
	var wg sync.WaitGroup
	start := make(chan struct{})
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 200; i++ {
				switch worker {
				case 0:
					device.MergeFirmwareReport(map[string]any{"state": "updating", "progress": float64(i % 100)}, time.Now())
				case 1:
					device.GetFirmware()
				case 2:
					_, _ = json.Marshal(device)
				case 3:
					device.ApplyBridgeFirmware(true, "Acme", "Bulb")
				}
			}
		}(worker)
	}
	close(start)
	wg.Wait()
}

func TestFirmwareUpdateRequestOverlayAndInstalledVersionClearsCheck(t *testing.T) {
	device := devices.NewDevice("0xupdate")
	available := true
	device.SetFirmwareCheck(devices.FirmwareCheck{
		Status: devices.FirmwareCheckStatusIdle, CheckedAt: "2026-12-29T10:00:00Z",
		UpdateAvailable: &available, Source: "https://example.test/fw.ota", ReleaseNotes: "notes",
	})
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	device.MergeFirmwareReport(map[string]any{"state": "available", "installed_version": "1.0", "latest_version": "1.1"}, at)

	overlay := device.GetFirmware().WithUpdateRequest(&devices.FirmwareUpdateRequest{
		State: devices.FirmwareUpdateRequestStateRequesting, Action: devices.FirmwareUpdateActionUpdate,
	})
	if overlay == nil || overlay.UpdateRequest == nil || overlay.UpdateRequest.State != devices.FirmwareUpdateRequestStateRequesting ||
		overlay.Check == nil || overlay.Check.Source != "https://example.test/fw.ota" {
		t.Fatalf("overlay summary = %+v", overlay)
	}
	if device.GetFirmware().UpdateRequest != nil {
		t.Fatal("WithUpdateRequest mutated the device summary")
	}
	if cleared := overlay.WithUpdateRequest(nil); cleared == nil || cleared.UpdateRequest != nil || cleared.State != devices.FirmwareStateAvailable {
		t.Fatalf("cleared overlay = %+v", cleared)
	}

	// Re-reporting the same installed version keeps the last check result.
	if _, changed := device.MergeFirmwareReport(map[string]any{"installed_version": "1.0"}, at.Add(time.Minute)); changed {
		t.Fatal("identical installed version reported a change")
	}
	if device.GetFirmware().Check == nil {
		t.Fatal("unchanged installed version cleared check result")
	}

	// A changed installed version invalidates the previous check result.
	summary, changed := device.MergeFirmwareReport(map[string]any{
		"state": "idle", "installed_version": "1.1", "latest_version": "1.1",
	}, at.Add(2*time.Minute))
	if !changed || summary.Check != nil || summary.InstalledVersion != "1.1" || summary.State != devices.FirmwareStateIdle {
		t.Fatalf("post-update summary = %+v changed=%v", summary, changed)
	}
}
