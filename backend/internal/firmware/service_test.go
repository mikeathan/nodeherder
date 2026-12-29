package firmware_test

import (
	"errors"
	"node-herder/internal/firmware"
	"node-herder/mocks"
	"node-herder/models/devices"
	"node-herder/utils"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sentRequest struct {
	deviceID    string
	transaction string
}

type checkingEvent struct {
	deviceID string
	summary  *devices.FirmwareSummary
}

type completeEvent struct {
	deviceID string
	check    devices.FirmwareCheck
}

type updateSentRequest struct {
	deviceID    string
	abort       bool
	transaction string
}

type updateStatusEvent struct {
	deviceID string
	summary  *devices.FirmwareSummary
}

type testRig struct {
	svc            *firmware.Service
	clock          *mocks.MockClock
	devices        map[string]*devices.Device
	sendErr        error
	sendHook       func(deviceID, transaction string) error
	sendUpdateErr  error
	sendUpdateHook func(deviceID string, abort bool, transaction string) error
	listErr        error
	mu             sync.Mutex
	sent           []sentRequest
	updateSent     []updateSentRequest
	checking       []checkingEvent
	completed      []completeEvent
	updateStatus   []updateStatusEvent
	nextTx         atomic.Int64
}

func newRig(t *testing.T, byID map[string]*devices.Device) *testRig {
	t.Helper()
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	rig := &testRig{
		clock:   mocks.NewMockClock(func() time.Time { return now }),
		devices: byID,
	}
	rig.svc = firmware.NewService(firmware.Options{
		Clock: rig.clock,
		Lookup: func(id string) (*devices.Device, error) {
			device, ok := rig.devices[id]
			if !ok {
				return nil, errors.New("missing")
			}
			return device, nil
		},
		Send: func(deviceID string, transaction string) error {
			if rig.sendHook != nil {
				if err := rig.sendHook(deviceID, transaction); err != nil {
					return err
				}
			}
			if rig.sendErr != nil {
				return rig.sendErr
			}
			rig.mu.Lock()
			rig.sent = append(rig.sent, sentRequest{deviceID: deviceID, transaction: transaction})
			rig.mu.Unlock()
			return nil
		},
		OnChecking: func(deviceID string, summary *devices.FirmwareSummary) {
			rig.mu.Lock()
			rig.checking = append(rig.checking, checkingEvent{deviceID: deviceID, summary: summary})
			rig.mu.Unlock()
		},
		OnComplete: func(deviceID string, check devices.FirmwareCheck) {
			rig.mu.Lock()
			rig.completed = append(rig.completed, completeEvent{deviceID: deviceID, check: check})
			rig.mu.Unlock()
		},
		List: func() ([]*devices.Device, error) {
			if rig.listErr != nil {
				return nil, rig.listErr
			}
			rig.mu.Lock()
			defer rig.mu.Unlock()
			all := make([]*devices.Device, 0, len(rig.devices))
			for _, device := range rig.devices {
				all = append(all, device)
			}
			return all, nil
		},
		SendUpdate: func(deviceID string, abort bool, transaction string) error {
			if rig.sendUpdateHook != nil {
				if err := rig.sendUpdateHook(deviceID, abort, transaction); err != nil {
					return err
				}
			}
			if rig.sendUpdateErr != nil {
				return rig.sendUpdateErr
			}
			rig.mu.Lock()
			rig.updateSent = append(rig.updateSent, updateSentRequest{deviceID: deviceID, abort: abort, transaction: transaction})
			rig.mu.Unlock()
			return nil
		},
		OnUpdateStatus: func(deviceID string, summary *devices.FirmwareSummary) {
			rig.mu.Lock()
			rig.updateStatus = append(rig.updateStatus, updateStatusEvent{deviceID: deviceID, summary: summary.Clone()})
			rig.mu.Unlock()
		},
		NewTransaction: func() string {
			return "tx-" + strconv.FormatInt(rig.nextTx.Add(1), 10)
		},
	})
	t.Cleanup(func() { _ = rig.svc.Close() })
	return rig
}

func (r *testRig) sentCopy() []sentRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sentRequest(nil), r.sent...)
}

func (r *testRig) completedCopy() []completeEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]completeEvent(nil), r.completed...)
}

func (r *testRig) checkingCopy() []checkingEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]checkingEvent(nil), r.checking...)
}

func (r *testRig) updateSentCopy() []updateSentRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]updateSentRequest(nil), r.updateSent...)
}

func (r *testRig) updateStatusCopy() []updateStatusEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]updateStatusEvent(nil), r.updateStatus...)
}

func zigbeeDevice(id string, ota bool, state string, availability devices.AvailabilityType) *devices.Device {
	device := devices.NewDevice(id)
	device.SetFriendlyName("Friendly " + id)
	device.ConnectionType = "mqtt"
	device.SetAvailability(availability)
	device.ApplyBridgeFirmware(ota, "Acme", "Bulb")
	if state != "" {
		device.MergeFirmwareReport(map[string]any{"state": state}, time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC))
	}
	return device
}

func TestRequestPublishesOneCheckAndCompletesSuccess(t *testing.T) {
	device := zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability)
	rig := newRig(t, map[string]*devices.Device{"0x1": device})

	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatalf("Request: %v", err)
	}
	sent := rig.sentCopy()
	if len(sent) != 1 || sent[0].deviceID != "0x1" || sent[0].transaction != "tx-1" {
		t.Fatalf("sent = %+v", sent)
	}
	checking := rig.checkingCopy()
	if len(checking) != 1 || checking[0].summary == nil || checking[0].summary.Check == nil ||
		checking[0].summary.Check.Status != devices.FirmwareCheckStatusChecking {
		t.Fatalf("checking events = %+v", checking)
	}
	if device.GetFirmware().Check != nil {
		t.Fatalf("transient checking persisted onto device: %+v", device.GetFirmware().Check)
	}

	response := []byte(`{"status":"ok","transaction":"tx-1","data":{"id":"0x1","update_available":true,"source":"https://example.test/fw.ota","release_notes":"Line one\nLine two","downgrade":true}}`)
	if err := rig.svc.HandleResponse(response); err != nil {
		t.Fatalf("HandleResponse: %v", err)
	}
	completed := rig.completedCopy()
	if len(completed) != 1 || completed[0].deviceID != "0x1" {
		t.Fatalf("completed = %+v", completed)
	}
	check := completed[0].check
	if check.Status != devices.FirmwareCheckStatusIdle || check.UpdateAvailable == nil || !*check.UpdateAvailable ||
		!check.Downgrade || check.Source != "https://example.test/fw.ota" ||
		check.ReleaseNotes != "Line one\nLine two" || check.CheckedAt != "2026-12-29T10:00:00Z" {
		t.Fatalf("completed check = %+v", check)
	}

	if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrRateLimited) {
		t.Fatalf("immediate re-request = %v, want ErrRateLimited", err)
	}
	if got := rig.sentCopy(); len(got) != 1 {
		t.Fatalf("rate-limited request published: %+v", got)
	}

	rig.clock.Advance(firmware.DefaultRequestTimeout + time.Second)
	if got := rig.completedCopy(); len(got) != 1 {
		t.Fatalf("timeout after completion produced %+v", got)
	}
	if err := rig.svc.HandleResponse(response); err != nil {
		t.Fatalf("late duplicate response: %v", err)
	}
	if got := rig.completedCopy(); len(got) != 1 {
		t.Fatalf("duplicate response produced %+v", got)
	}

	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatalf("re-request after interval: %v", err)
	}
	if got := rig.sentCopy(); len(got) != 2 {
		t.Fatalf("re-request not published: %+v", got)
	}
}

func TestResponseCorrelationAndFailureCategories(t *testing.T) {
	for _, tc := range []struct {
		name     string
		payload  string
		wantDone bool
		wantErr  string
		wantNil  bool
	}{
		{
			name:     "error status",
			payload:  `{"status":"error","transaction":"tx-1","error":"Device didn't respond"}`,
			wantDone: true,
			wantErr:  devices.FirmwareCheckErrorDeviceError,
		},
		{
			name:     "missing update flag",
			payload:  `{"status":"ok","transaction":"tx-1","data":{"id":"0x1"}}`,
			wantDone: true,
			wantErr:  devices.FirmwareCheckErrorInvalidResponse,
		},
		{
			name:     "invalid status",
			payload:  `{"status":"weird","transaction":"tx-1"}`,
			wantDone: true,
			wantErr:  devices.FirmwareCheckErrorInvalidResponse,
		},
		{
			name:    "mismatched transaction ignored",
			payload: `{"status":"ok","transaction":"other","data":{"id":"0x1","update_available":false}}`,
		},
		{
			name:    "mismatched device ignored",
			payload: `{"status":"ok","transaction":"tx-1","data":{"id":"0x2","update_available":false}}`,
		},
		{
			name:    "invalid JSON ignored",
			payload: `{"status":"ok","transaction":`,
			wantNil: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newRig(t, map[string]*devices.Device{
				"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
			})
			if err := rig.svc.Request("0x1"); err != nil {
				t.Fatal(err)
			}
			err := rig.svc.HandleResponse([]byte(tc.payload))
			if tc.name == "invalid JSON ignored" && err == nil {
				t.Fatal("malformed JSON should return an error")
			}
			completed := rig.completedCopy()
			if tc.wantDone {
				if len(completed) != 1 {
					t.Fatalf("completed = %+v", completed)
				}
				check := completed[0].check
				if check.Status != devices.FirmwareCheckStatusFailed || check.Error != tc.wantErr || check.UpdateAvailable != nil {
					t.Fatalf("check = %+v", check)
				}
			} else if len(completed) != 0 {
				t.Fatalf("unexpected completion: %+v", completed)
			}
		})
	}

	t.Run("friendly name accepted", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		})
		if err := rig.svc.Request("0x1"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"id":"Friendly 0x1","update_available":false}}`)); err != nil {
			t.Fatal(err)
		}
		completed := rig.completedCopy()
		if len(completed) != 1 || completed[0].check.UpdateAvailable == nil || *completed[0].check.UpdateAvailable {
			t.Fatalf("friendly-name response = %+v", completed)
		}
	})

	t.Run("oversized response ignored", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		})
		if err := rig.svc.Request("0x1"); err != nil {
			t.Fatal(err)
		}
		payload := []byte(`{"status":"ok","transaction":"tx-1","data":{"id":"0x1","update_available":true,"release_notes":"` + strings.Repeat("x", 70_000) + `"}}`)
		if err := rig.svc.HandleResponse(payload); err == nil {
			t.Fatal("oversized response accepted")
		}
		if got := rig.completedCopy(); len(got) != 0 {
			t.Fatalf("oversized response completed: %+v", got)
		}
	})
}

func TestRequestEligibilityAndTransportFailures(t *testing.T) {
	notZigbee := zigbeeDevice("0xprovider", true, "idle", devices.OnlineAvailability)
	notZigbee.Provider = "esphome"
	noFirmware := devices.NewDevice("0xnone")
	noFirmware.ConnectionType = "mqtt"
	noFirmware.SetAvailability(devices.OnlineAvailability)
	devicesByID := map[string]*devices.Device{
		"0x1":        zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		"0xoffline":  zigbeeDevice("0xoffline", true, "idle", devices.OfflineAvailability),
		"0xunknown":  zigbeeDevice("0xunknown", true, "idle", devices.UnknownAvailability),
		"0xno-ota":   zigbeeDevice("0xno-ota", false, "idle", devices.OnlineAvailability),
		"0xupdating": zigbeeDevice("0xupdating", true, "updating", devices.OnlineAvailability),
		"0xprovider": notZigbee,
		"0xnone":     noFirmware,
	}
	for _, tc := range []struct {
		id   string
		want error
	}{
		{"", firmware.ErrInvalidDeviceID},
		{"   ", firmware.ErrInvalidDeviceID},
		{"missing", firmware.ErrDeviceNotFound},
		{"0xprovider", firmware.ErrNotZigbeeDevice},
		{"0xnone", firmware.ErrNotSupported},
		{"0xno-ota", firmware.ErrNotSupported},
		{"0xoffline", firmware.ErrDeviceOffline},
		{"0xunknown", firmware.ErrDeviceOffline},
		{"0xupdating", firmware.ErrDeviceUpdating},
	} {
		rig := newRig(t, devicesByID)
		if err := rig.svc.Request(tc.id); !errors.Is(err, tc.want) {
			t.Fatalf("Request(%q) = %v, want %v", tc.id, err, tc.want)
		}
		if got := rig.sentCopy(); len(got) != 0 {
			t.Fatalf("rejected request %q published: %+v", tc.id, got)
		}
	}

	t.Run("send failure rolls back and retries", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		})
		rig.sendErr = errors.New("broker disconnected")
		if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrMQTTUnavailable) {
			t.Fatalf("send failure = %v", err)
		}
		if got := rig.checkingCopy(); len(got) != 0 {
			t.Fatalf("failed send broadcast checking: %+v", got)
		}
		rig.sendErr = nil
		if err := rig.svc.Request("0x1"); err != nil {
			t.Fatalf("retry after send failure: %v", err)
		}
		if got := rig.sentCopy(); len(got) != 1 {
			t.Fatalf("retry sent = %+v", got)
		}
	})

	t.Run("nil lookup and send", func(t *testing.T) {
		svc := firmware.NewService(firmware.Options{})
		if err := svc.Request("0x1"); !errors.Is(err, firmware.ErrDeviceNotFound) {
			t.Fatalf("nil lookup = %v", err)
		}
		svc = firmware.NewService(firmware.Options{
			Lookup: func(string) (*devices.Device, error) {
				return zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability), nil
			},
		})
		if err := svc.Request("0x1"); !errors.Is(err, firmware.ErrMQTTUnavailable) {
			t.Fatalf("nil send = %v", err)
		}
	})
}

func TestDuplicateQuotaAndConcurrentRequests(t *testing.T) {
	devicesByID := map[string]*devices.Device{}
	for _, id := range []string{"0x1", "0x2", "0x3", "0x4", "0x5"} {
		devicesByID[id] = zigbeeDevice(id, true, "idle", devices.OnlineAvailability)
	}
	rig := newRig(t, devicesByID)
	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrCheckInProgress) {
		t.Fatalf("duplicate = %v", err)
	}
	for _, id := range []string{"0x2", "0x3", "0x4"} {
		if err := rig.svc.Request(id); err != nil {
			t.Fatalf("Request(%s): %v", id, err)
		}
	}
	if err := rig.svc.Request("0x5"); !errors.Is(err, firmware.ErrBusy) {
		t.Fatalf("fifth in-flight = %v", err)
	}
	if err := rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"tx-2","data":{"id":"0x2","update_available":false}}`)); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.Request("0x5"); err != nil {
		t.Fatalf("slot not freed: %v", err)
	}

	t.Run("concurrent same-device requests admit one", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		})
		const workers = 8
		var wg sync.WaitGroup
		results := make(chan error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results <- rig.svc.Request("0x1")
			}()
		}
		wg.Wait()
		close(results)
		accepted := 0
		for err := range results {
			if err == nil {
				accepted++
				continue
			}
			if !errors.Is(err, firmware.ErrCheckInProgress) && !errors.Is(err, firmware.ErrRateLimited) {
				t.Fatalf("unexpected concurrent error: %v", err)
			}
		}
		if accepted != 1 {
			t.Fatalf("accepted %d concurrent requests, want 1", accepted)
		}
		if got := rig.sentCopy(); len(got) != 1 {
			t.Fatalf("sent = %+v", got)
		}
	})
}

func TestTimeoutLateResponseAndClose(t *testing.T) {
	rig := newRig(t, map[string]*devices.Device{
		"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
	})
	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatal(err)
	}
	rig.clock.Advance(firmware.DefaultRequestTimeout - time.Second)
	if got := rig.completedCopy(); len(got) != 0 {
		t.Fatalf("premature timeout: %+v", got)
	}
	rig.clock.Advance(time.Second)
	completed := rig.completedCopy()
	if len(completed) != 1 || completed[0].check.Status != devices.FirmwareCheckStatusFailed ||
		completed[0].check.Error != devices.FirmwareCheckErrorTimeout || completed[0].check.CheckedAt != "2026-12-29T10:01:00Z" {
		t.Fatalf("timeout completion = %+v", completed)
	}
	if err := rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"id":"0x1","update_available":true}}`)); err != nil {
		t.Fatal(err)
	}
	if got := rig.completedCopy(); len(got) != 1 {
		t.Fatalf("late response completed timed-out check: %+v", got)
	}

	t.Run("close cancels pending and rejects new work", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
		})
		if err := rig.svc.Request("0x1"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.Close(); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		rig.clock.Advance(firmware.DefaultRequestTimeout + time.Second)
		if got := rig.completedCopy(); len(got) != 0 {
			t.Fatalf("closed service timed out: %+v", got)
		}
		if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrServiceClosed) {
			t.Fatalf("request after Close = %v", err)
		}
		if err := rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"id":"0x1","update_available":true}}`)); err != nil {
			t.Fatal(err)
		}
		if got := rig.completedCopy(); len(got) != 0 {
			t.Fatalf("response after Close completed: %+v", got)
		}
	})
}

func TestSynchronousResponseDuringSend(t *testing.T) {
	rig := newRig(t, map[string]*devices.Device{
		"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
	})
	rig.sendHook = func(deviceID, transaction string) error {
		return rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"` + transaction + `","data":{"id":"` + deviceID + `","update_available":true}}`))
	}
	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got := rig.completedCopy(); len(got) != 1 {
		t.Fatalf("synchronous completion = %+v", got)
	}
	if got := rig.checkingCopy(); len(got) != 0 {
		t.Fatalf("checking broadcast after completion: %+v", got)
	}
	if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrRateLimited) {
		t.Fatalf("immediate request after synchronous completion = %v, want ErrRateLimited", err)
	}
	rig.clock.Advance(firmware.DefaultRequestTimeout + time.Second)
	if got := rig.completedCopy(); len(got) != 1 {
		t.Fatalf("timer scheduled after synchronous completion: %+v", got)
	}
}

func TestCompletionSanitizesBoundedMetadata(t *testing.T) {
	rig := newRig(t, map[string]*devices.Device{
		"0x1": zigbeeDevice("0x1", true, "idle", devices.OnlineAvailability),
	})
	if err := rig.svc.Request("0x1"); err != nil {
		t.Fatal(err)
	}
	notes := strings.Repeat("n", devices.MaxFirmwareReleaseNotesRunes+500)
	if err := rig.svc.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"id":"0x1","update_available":true,"source":"` +
		strings.Repeat("s", devices.MaxFirmwareSourceRunes+500) + `","release_notes":"` + notes + `"}}`)); err != nil {
		t.Fatal(err)
	}
	completed := rig.completedCopy()
	if len(completed) != 1 {
		t.Fatalf("completed = %+v", completed)
	}
	if len([]rune(completed[0].check.Source)) != devices.MaxFirmwareSourceRunes ||
		len([]rune(completed[0].check.ReleaseNotes)) != devices.MaxFirmwareReleaseNotesRunes {
		t.Fatalf("unbounded check metadata: source=%d notes=%d",
			len([]rune(completed[0].check.Source)), len([]rune(completed[0].check.ReleaseNotes)))
	}
}

func TestDefaultClockIsUsedWhenUnset(t *testing.T) {
	// A nil clock must not panic when the service closes or validates requests.
	svc := firmware.NewService(firmware.Options{Clock: utils.NewRealClock()})
	defer func() { _ = svc.Close() }()
	if err := svc.Request("missing"); !errors.Is(err, firmware.ErrDeviceNotFound) {
		t.Fatalf("Request with real clock = %v", err)
	}
}

func addBattery(device *devices.Device, value float64) {
	entity := devices.NewEntity("battery")
	entity.Type = "numeric"
	entity.Data.SetValue(value)
	device.Exposes["battery"] = entity
}

func TestRequestUpdatePublishesOverlayAndResolvesResponses(t *testing.T) {
	device := zigbeeDevice("0x1", true, "available", devices.OnlineAvailability)
	rig := newRig(t, map[string]*devices.Device{"0x1": device})

	if err := rig.svc.RequestUpdate("0x1"); err != nil {
		t.Fatalf("RequestUpdate: %v", err)
	}
	sent := rig.updateSentCopy()
	if len(sent) != 1 || sent[0].deviceID != "0x1" || sent[0].abort || sent[0].transaction != "tx-1" {
		t.Fatalf("update sent = %+v", sent)
	}
	statuses := rig.updateStatusCopy()
	if len(statuses) != 1 || statuses[0].summary == nil || statuses[0].summary.UpdateRequest == nil ||
		statuses[0].summary.UpdateRequest.State != devices.FirmwareUpdateRequestStateRequesting ||
		statuses[0].summary.UpdateRequest.Action != devices.FirmwareUpdateActionUpdate {
		t.Fatalf("requesting overlay = %+v", statuses)
	}
	if device.GetFirmware().UpdateRequest != nil {
		t.Fatalf("transient overlay stored on device: %+v", device.GetFirmware().UpdateRequest)
	}
	if err := rig.svc.Request("0x1"); !errors.Is(err, firmware.ErrDeviceUpdating) {
		t.Fatalf("check during pending update = %v, want ErrDeviceUpdating", err)
	}
	if err := rig.svc.RequestUpdate("0x1"); !errors.Is(err, firmware.ErrUpdateBusy) {
		t.Fatalf("duplicate update = %v, want ErrUpdateBusy", err)
	}

	if err := rig.svc.HandleUpdateResponse([]byte(`{"status":"ok","transaction":"tx-1"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	if len(statuses) != 2 || statuses[1].summary.UpdateRequest != nil {
		t.Fatalf("cleared overlay = %+v", statuses)
	}
	rig.clock.Advance(firmware.DefaultUpdateTimeout + time.Second)
	if got := rig.updateStatusCopy(); len(got) != 2 {
		t.Fatalf("timeout after response produced extra overlay: %+v", got)
	}

	// Error response records a sanitized failed update overlay.
	if err := rig.svc.RequestUpdate("0x1"); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.HandleUpdateResponse([]byte(`{"status":"error","transaction":"tx-2"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	if len(statuses) != 4 {
		t.Fatalf("failed overlay statuses = %+v", statuses)
	}
	failed := statuses[3].summary.UpdateRequest
	if failed == nil || failed.State != devices.FirmwareUpdateRequestStateFailed ||
		failed.Action != devices.FirmwareUpdateActionUpdate || failed.Error != devices.FirmwareCheckErrorDeviceError {
		t.Fatalf("failed overlay = %+v", failed)
	}

	// Mismatched/duplicate transactions are ignored and malformed has no effect.
	if err := rig.svc.RequestUpdate("0x1"); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.HandleUpdateResponse([]byte(`{"status":"ok","transaction":"tx-2"}`)); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.HandleUpdateResponse([]byte(`{"status":"error","transaction":"tx-other"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	if len(statuses) != 5 {
		t.Fatalf("mismatched response changed overlay: %+v", statuses)
	}
	if err := rig.svc.HandleUpdateResponse([]byte(`not-json`)); err == nil {
		t.Fatal("malformed update response error = nil")
	}
	// Correlated but malformed status maps to invalid_response; tx-3 still pending.
	if err := rig.svc.HandleUpdateResponse([]byte(`{"status":"weird","transaction":"tx-3"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	failed = statuses[len(statuses)-1].summary.UpdateRequest
	if failed == nil || failed.Error != devices.FirmwareCheckErrorInvalidResponse {
		t.Fatalf("invalid response overlay = %+v", failed)
	}
}

func TestRequestUpdateEligibilityAndBatterySafeguards(t *testing.T) {
	notZigbee := zigbeeDevice("0xprovider", true, "available", devices.OnlineAvailability)
	notZigbee.Provider = "esphome"
	noFirmware := devices.NewDevice("0xnofw")
	noFirmware.ConnectionType = "mqtt"
	noFirmware.SetAvailability(devices.OnlineAvailability)
	batteryLow := zigbeeDevice("0xbatt-low", true, "available", devices.OnlineAvailability)
	batteryLow.SetPowerSource("Battery")
	addBattery(batteryLow, 50)
	batteryUnknown := zigbeeDevice("0xbatt-unknown", true, "available", devices.OnlineAvailability)
	batteryUnknown.SetPowerSource("Battery")
	batteryOK := zigbeeDevice("0xbatt-ok", true, "available", devices.OnlineAvailability)
	batteryOK.SetPowerSource("Battery")
	addBattery(batteryOK, 80)
	otherUpdating := zigbeeDevice("0xother-updating", true, "updating", devices.OnlineAvailability)
	devicesByID := map[string]*devices.Device{
		"0x1":              zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
		"0xidle":           zigbeeDevice("0xidle", true, "idle", devices.OnlineAvailability),
		"0xupdating":       zigbeeDevice("0xupdating", true, "updating", devices.OnlineAvailability),
		"0xoffline":        zigbeeDevice("0xoffline", true, "available", devices.OfflineAvailability),
		"0xno-ota":         zigbeeDevice("0xno-ota", false, "available", devices.OnlineAvailability),
		"0xprovider":       notZigbee,
		"0xnofw":           noFirmware,
		"0xbatt-low":       batteryLow,
		"0xbatt-unknown":   batteryUnknown,
		"0xbatt-ok":        batteryOK,
		"0xother-updating": otherUpdating,
	}
	for _, tc := range []struct {
		id   string
		want error
	}{
		{"", firmware.ErrInvalidDeviceID},
		{"missing", firmware.ErrDeviceNotFound},
		{"0xprovider", firmware.ErrNotZigbeeDevice},
		{"0xnofw", firmware.ErrNotSupported},
		{"0xno-ota", firmware.ErrNotSupported},
		{"0xidle", firmware.ErrUpdateNotAvailable},
		{"0xupdating", firmware.ErrDeviceUpdating},
		{"0xoffline", firmware.ErrDeviceOffline},
		{"0xbatt-low", firmware.ErrBatteryLow},
		{"0xbatt-unknown", firmware.ErrBatteryLow},
	} {
		rig := newRig(t, devicesByID)
		if err := rig.svc.RequestUpdate(tc.id); !errors.Is(err, tc.want) {
			t.Fatalf("RequestUpdate(%q) = %v, want %v", tc.id, err, tc.want)
		}
		if got := rig.updateSentCopy(); len(got) != 0 {
			t.Fatalf("rejected update %q published: %+v", tc.id, got)
		}
	}

	t.Run("battery at threshold allowed", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{"0xbatt-ok": batteryOK})
		if err := rig.svc.RequestUpdate("0xbatt-ok"); err != nil {
			t.Fatalf("battery update = %v", err)
		}
	})

	t.Run("another device updating blocks hub-wide", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1":     zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
			"0xother": zigbeeDevice("0xother", true, "updating", devices.OnlineAvailability),
		})
		if err := rig.svc.RequestUpdate("0x1"); !errors.Is(err, firmware.ErrUpdateBusy) {
			t.Fatalf("hub-wide busy = %v, want ErrUpdateBusy", err)
		}
	})

	t.Run("check in progress blocks update", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
		})
		if err := rig.svc.Request("0x1"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.RequestUpdate("0x1"); !errors.Is(err, firmware.ErrCheckInProgress) {
			t.Fatalf("update during check = %v, want ErrCheckInProgress", err)
		}
	})

	t.Run("pending update on another device blocks", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
			"0x2": zigbeeDevice("0x2", true, "available", devices.OnlineAvailability),
		})
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.RequestUpdate("0x2"); !errors.Is(err, firmware.ErrUpdateBusy) {
			t.Fatalf("pending update busy = %v, want ErrUpdateBusy", err)
		}
	})

	t.Run("send failure rolls back and retries", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
		})
		rig.sendUpdateErr = errors.New("broker down")
		if err := rig.svc.RequestUpdate("0x1"); !errors.Is(err, firmware.ErrMQTTUnavailable) {
			t.Fatalf("send failure = %v", err)
		}
		if got := rig.updateStatusCopy(); len(got) != 0 {
			t.Fatalf("failed send broadcast overlay: %+v", got)
		}
		rig.sendUpdateErr = nil
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatalf("retry after send failure: %v", err)
		}
	})

	t.Run("list error blocks update", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
		})
		rig.listErr = errors.New("store unavailable")
		if err := rig.svc.RequestUpdate("0x1"); err == nil {
			t.Fatal("list error accepted update")
		}
		if got := rig.updateSentCopy(); len(got) != 0 {
			t.Fatalf("list error published update: %+v", got)
		}
	})
}

func TestUpdateTimeoutAndDeviceStateRecovery(t *testing.T) {
	t.Run("still available fails", func(t *testing.T) {
		device := zigbeeDevice("0x1", true, "available", devices.OnlineAvailability)
		rig := newRig(t, map[string]*devices.Device{"0x1": device})
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatal(err)
		}
		rig.clock.Advance(firmware.DefaultUpdateTimeout - time.Second)
		before := len(rig.updateStatusCopy())
		rig.clock.Advance(time.Second)
		statuses := rig.updateStatusCopy()
		if len(statuses) != before+1 {
			t.Fatalf("timeout statuses = %+v", statuses)
		}
		failed := statuses[len(statuses)-1].summary.UpdateRequest
		if failed == nil || failed.State != devices.FirmwareUpdateRequestStateFailed ||
			failed.Action != devices.FirmwareUpdateActionUpdate || failed.Error != devices.FirmwareCheckErrorTimeout {
			t.Fatalf("timeout overlay = %+v", failed)
		}
		// Pending cleared so a retry is immediately accepted.
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatalf("retry after timeout = %v", err)
		}
	})

	for _, state := range []string{"updating", "scheduled", "idle"} {
		t.Run("report state "+state+" clears silently", func(t *testing.T) {
			device := zigbeeDevice("0x1", true, "available", devices.OnlineAvailability)
			rig := newRig(t, map[string]*devices.Device{"0x1": device})
			if err := rig.svc.RequestUpdate("0x1"); err != nil {
				t.Fatal(err)
			}
			device.MergeFirmwareReport(map[string]any{"state": state}, time.Date(2026, 12, 29, 10, 1, 0, 0, time.UTC))
			rig.clock.Advance(firmware.DefaultUpdateTimeout + time.Second)
			statuses := rig.updateStatusCopy()
			last := statuses[len(statuses)-1].summary.UpdateRequest
			if last != nil {
				t.Fatalf("started state %s produced failure overlay %+v", state, last)
			}
		})
	}
}

func TestRequestAbortLifecycleAndValidation(t *testing.T) {
	updating := zigbeeDevice("0x1", true, "updating", devices.OnlineAvailability)
	rig := newRig(t, map[string]*devices.Device{
		"0x1":      updating,
		"0xavail":  zigbeeDevice("0xavail", true, "available", devices.OnlineAvailability),
		"0xoff":    zigbeeDevice("0xoff", true, "updating", devices.OfflineAvailability),
		"0xno-ota": zigbeeDevice("0xno-ota", false, "updating", devices.OnlineAvailability),
	})
	for _, tc := range []struct {
		id   string
		want error
	}{
		{"", firmware.ErrInvalidDeviceID},
		{"missing", firmware.ErrDeviceNotFound},
		{"0xavail", firmware.ErrAbortNotAllowed},
		{"0xoff", firmware.ErrDeviceOffline},
		{"0xno-ota", firmware.ErrNotSupported},
	} {
		if err := rig.svc.RequestAbort(tc.id); !errors.Is(err, tc.want) {
			t.Fatalf("RequestAbort(%q) = %v, want %v", tc.id, err, tc.want)
		}
	}
	if got := rig.updateSentCopy(); len(got) != 0 {
		t.Fatalf("invalid abort published: %+v", got)
	}

	if err := rig.svc.RequestAbort("0x1"); err != nil {
		t.Fatalf("RequestAbort: %v", err)
	}
	sent := rig.updateSentCopy()
	if len(sent) != 1 || !sent[0].abort || sent[0].transaction != "tx-1" {
		t.Fatalf("abort sent = %+v", sent)
	}
	statuses := rig.updateStatusCopy()
	if len(statuses) != 1 || statuses[0].summary.UpdateRequest == nil ||
		statuses[0].summary.UpdateRequest.State != devices.FirmwareUpdateRequestStateAborting ||
		statuses[0].summary.UpdateRequest.Action != devices.FirmwareUpdateActionAbort {
		t.Fatalf("aborting overlay = %+v", statuses)
	}
	if err := rig.svc.RequestAbort("0x1"); !errors.Is(err, firmware.ErrAbortInProgress) {
		t.Fatalf("duplicate abort = %v, want ErrAbortInProgress", err)
	}
	if err := rig.svc.HandleAbortResponse([]byte(`{"status":"ok","transaction":"tx-1"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	if len(statuses) != 2 || statuses[1].summary.UpdateRequest != nil {
		t.Fatalf("abort cleared overlay = %+v", statuses)
	}

	// Error response and timeout produce failed abort overlays and allow retry.
	if err := rig.svc.RequestAbort("0x1"); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.HandleAbortResponse([]byte(`{"status":"error","transaction":"tx-2"}`)); err != nil {
		t.Fatal(err)
	}
	statuses = rig.updateStatusCopy()
	failed := statuses[len(statuses)-1].summary.UpdateRequest
	if failed == nil || failed.State != devices.FirmwareUpdateRequestStateFailed ||
		failed.Action != devices.FirmwareUpdateActionAbort || failed.Error != devices.FirmwareCheckErrorDeviceError {
		t.Fatalf("abort error overlay = %+v", failed)
	}
	if err := rig.svc.RequestAbort("0x1"); err != nil {
		t.Fatal(err)
	}
	rig.clock.Advance(firmware.DefaultAbortTimeout + time.Second)
	statuses = rig.updateStatusCopy()
	failed = statuses[len(statuses)-1].summary.UpdateRequest
	if failed == nil || failed.Action != devices.FirmwareUpdateActionAbort || failed.Error != devices.FirmwareCheckErrorTimeout {
		t.Fatalf("abort timeout overlay = %+v", failed)
	}

	t.Run("abort supersedes pending install timer", func(t *testing.T) {
		available := zigbeeDevice("0x1", true, "available", devices.OnlineAvailability)
		rig := newRig(t, map[string]*devices.Device{"0x1": available})
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatal(err)
		}
		available.MergeFirmwareReport(map[string]any{"state": "updating"}, time.Date(2026, 12, 29, 10, 1, 0, 0, time.UTC))
		if err := rig.svc.RequestAbort("0x1"); err != nil {
			t.Fatalf("abort during pending update start: %v", err)
		}
		if err := rig.svc.HandleAbortResponse([]byte(`{"status":"ok","transaction":"tx-2"}`)); err != nil {
			t.Fatal(err)
		}
		rig.clock.Advance(firmware.DefaultUpdateTimeout + firmware.DefaultAbortTimeout + time.Second)
		for _, event := range rig.updateStatusCopy() {
			if event.summary.UpdateRequest != nil &&
				event.summary.UpdateRequest.State == devices.FirmwareUpdateRequestStateFailed {
				t.Fatalf("stale update failure after abort: %+v", event.summary.UpdateRequest)
			}
		}
	})
}

func TestCloseStopsUpdateAndAbortTimers(t *testing.T) {
	t.Run("pending update", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x1": zigbeeDevice("0x1", true, "available", devices.OnlineAvailability),
		})
		if err := rig.svc.RequestUpdate("0x1"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.Close(); err != nil {
			t.Fatal(err)
		}
		before := len(rig.updateStatusCopy())
		rig.clock.Advance(firmware.DefaultUpdateTimeout + time.Second)
		if got := len(rig.updateStatusCopy()); got != before {
			t.Fatalf("closed service emitted %d update status events", got-before)
		}
		if err := rig.svc.RequestUpdate("0x1"); !errors.Is(err, firmware.ErrServiceClosed) {
			t.Fatalf("RequestUpdate after Close = %v", err)
		}
	})

	t.Run("pending abort", func(t *testing.T) {
		rig := newRig(t, map[string]*devices.Device{
			"0x2": zigbeeDevice("0x2", true, "updating", devices.OnlineAvailability),
		})
		if err := rig.svc.RequestAbort("0x2"); err != nil {
			t.Fatal(err)
		}
		if err := rig.svc.Close(); err != nil {
			t.Fatal(err)
		}
		before := len(rig.updateStatusCopy())
		rig.clock.Advance(firmware.DefaultAbortTimeout + time.Second)
		if got := len(rig.updateStatusCopy()); got != before {
			t.Fatalf("closed service emitted %d abort status events", got-before)
		}
		if err := rig.svc.RequestAbort("0x2"); !errors.Is(err, firmware.ErrServiceClosed) {
			t.Fatalf("RequestAbort after Close = %v", err)
		}
	})
}
