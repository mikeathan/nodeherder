package controllers

import (
	"node-herder/internal/firmware"
	"node-herder/models/devices"
	"strings"
	"testing"
	"time"
)

func firmwareCheckDevice() *devices.Device {
	device := devices.NewDevice("0xota")
	device.ConnectionType = "mqtt"
	device.SetFriendlyName("OTA Bulb")
	device.SetAvailability(devices.OnlineAvailability)
	device.ApplyBridgeFirmware(true, "Acme", "Bulb")
	device.MergeFirmwareReport(map[string]any{"state": "idle"}, time.Now())
	return device
}

func TestBridgeFirmwareCheckResponseHandlerForwardsCorrelatedResponse(t *testing.T) {
	device := firmwareCheckDevice()
	completed := make(chan devices.FirmwareCheck, 1)
	service := firmware.NewService(firmware.Options{
		Lookup: func(id string) (*devices.Device, error) {
			if id == device.Id {
				return device, nil
			}
			return nil, nil
		},
		Send:           func(string, string) error { return nil },
		NewTransaction: func() string { return "tx-fw" },
		OnComplete: func(_ string, check devices.FirmwareCheck) {
			completed <- check
		},
	})
	t.Cleanup(func() { _ = service.Close() })
	if err := service.Request(device.Id); err != nil {
		t.Fatalf("Request: %v", err)
	}

	handler := newBridgeFirmwareCheckResponseHandler(service)
	if err := handler.ProcessPayload("bridge/response/device/ota_update/check", "mqtt", []byte(`{"status":"ok","transaction":"tx-fw","data":{"id":"0xota","update_available":true,"release_notes":"Fixes"}}`)); err != nil {
		t.Fatalf("ProcessPayload: %v", err)
	}
	select {
	case check := <-completed:
		if check.Status != devices.FirmwareCheckStatusIdle || check.UpdateAvailable == nil || !*check.UpdateAvailable ||
			check.ReleaseNotes != "Fixes" {
			t.Fatalf("completed check = %+v", check)
		}
	case <-time.After(time.Second):
		t.Fatal("matching response did not complete the pending check")
	}

	// Other topics and a nil service are ignored.
	if err := handler.ProcessPayload("bridge/response/device/ota_update/update", "mqtt", []byte(`{}`)); err != nil {
		t.Fatalf("unrelated topic: %v", err)
	}
	if err := newBridgeFirmwareCheckResponseHandler(nil).ProcessPayload("bridge/response/device/ota_update/check", "mqtt", []byte(`{"status":"ok","transaction":"tx-fw","data":{"id":"0xota","update_available":false}}`)); err != nil {
		t.Fatalf("nil service: %v", err)
	}
}

func TestBridgeFirmwareCheckResponseHandlerSanitizesMalformedErrors(t *testing.T) {
	service := firmware.NewService(firmware.Options{
		Lookup: func(string) (*devices.Device, error) { return firmwareCheckDevice(), nil },
		Send:   func(string, string) error { return nil },
	})
	t.Cleanup(func() { _ = service.Close() })
	handler := newBridgeFirmwareCheckResponseHandler(service)
	err := handler.ProcessPayload("bridge/response/device/ota_update/check", "mqtt", []byte(`{"status":"ok","transaction":"`+strings.Repeat("x", 200000)+`"}`))
	if err == nil || strings.Contains(err.Error(), strings.Repeat("x", 100)) {
		t.Fatalf("malformed response error = %v", err)
	}
}

func TestBridgeFirmwareUpdateAndAbortResponseHandlersRouteExactTopics(t *testing.T) {
	device := firmwareCheckDevice()
	device.MergeFirmwareReport(map[string]any{"state": "available"}, time.Now())
	statuses := make(chan devices.FirmwareSummary, 4)
	service := firmware.NewService(firmware.Options{
		Lookup: func(id string) (*devices.Device, error) {
			if id == device.Id {
				return device, nil
			}
			return nil, nil
		},
		Send:       func(string, string) error { return nil },
		SendUpdate: func(string, bool, string) error { return nil },
		NewTransaction: func() string {
			return "tx-op"
		},
		OnUpdateStatus: func(_ string, summary *devices.FirmwareSummary) {
			statuses <- *summary.Clone()
		},
	})
	t.Cleanup(func() { _ = service.Close() })
	if err := service.RequestUpdate(device.Id); err != nil {
		t.Fatalf("RequestUpdate: %v", err)
	}
	updateHandler := newBridgeFirmwareUpdateResponseHandler(service)
	if err := updateHandler.ProcessPayload("bridge/response/device/ota_update/check", "mqtt", []byte(`{"status":"ok","transaction":"tx-op"}`)); err != nil {
		t.Fatalf("wrong update topic: %v", err)
	}
	if err := updateHandler.ProcessPayload("bridge/response/device/ota_update/update", "mqtt", []byte(`{"status":"ok","transaction":"tx-op"}`)); err != nil {
		t.Fatalf("update response: %v", err)
	}
	if got := <-statuses; got.UpdateRequest == nil || got.UpdateRequest.State != devices.FirmwareUpdateRequestStateRequesting {
		t.Fatalf("requesting overlay = %+v", got.UpdateRequest)
	}
	if got := <-statuses; got.UpdateRequest != nil {
		t.Fatalf("cleared overlay = %+v", got.UpdateRequest)
	}

	device.MergeFirmwareReport(map[string]any{"state": "updating"}, time.Now())
	if err := service.RequestAbort(device.Id); err != nil {
		t.Fatalf("RequestAbort: %v", err)
	}
	abortHandler := newBridgeFirmwareAbortResponseHandler(service)
	if err := abortHandler.ProcessPayload("bridge/response/device/ota_update/update", "mqtt", []byte(`{"status":"ok","transaction":"tx-op"}`)); err != nil {
		t.Fatalf("wrong abort topic: %v", err)
	}
	if err := abortHandler.ProcessPayload("bridge/response/device/ota_update/update/abort", "mqtt", []byte(`{"status":"error","transaction":"tx-op"}`)); err != nil {
		t.Fatalf("abort response: %v", err)
	}
	if got := <-statuses; got.UpdateRequest == nil || got.UpdateRequest.State != devices.FirmwareUpdateRequestStateAborting {
		t.Fatalf("aborting overlay = %+v", got.UpdateRequest)
	}
	if got := <-statuses; got.UpdateRequest == nil || got.UpdateRequest.State != devices.FirmwareUpdateRequestStateFailed ||
		got.UpdateRequest.Action != devices.FirmwareUpdateActionAbort {
		t.Fatalf("failed abort overlay = %+v", got.UpdateRequest)
	}
}
