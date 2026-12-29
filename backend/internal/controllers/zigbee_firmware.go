package controllers

import (
	"node-herder/internal/firmware"
	"strings"
)

// bridgeFirmwareCheckResponseHandler routes one Zigbee2MQTT OTA check response
// to the firmware check coordinator (spec 156). It never exposes raw payloads.
type bridgeFirmwareCheckResponseHandler struct {
	topic   string
	service *firmware.Service
}

func newBridgeFirmwareCheckResponseHandler(service *firmware.Service) *bridgeFirmwareCheckResponseHandler {
	return &bridgeFirmwareCheckResponseHandler{
		topic:   "bridge/response/device/ota_update/check",
		service: service,
	}
}

// ProcessPayload accepts only the firmware check response topic and ignores it
// when no check service is wired. The service handles correlation and timeout.
func (h *bridgeFirmwareCheckResponseHandler) ProcessPayload(id string, _ string, payload []byte) error {
	if !strings.HasPrefix(id, h.topic) || h.service == nil {
		return nil
	}
	return h.service.HandleResponse(payload)
}

// bridgeFirmwareOperationResponseHandler routes the update/abort response
// topics to their matching coordinator methods without logging raw payloads.
type bridgeFirmwareOperationResponseHandler struct {
	topic   string
	service *firmware.Service
	handle  func([]byte) error
}

func newBridgeFirmwareUpdateResponseHandler(service *firmware.Service) *bridgeFirmwareOperationResponseHandler {
	var handle func([]byte) error
	if service != nil {
		handle = service.HandleUpdateResponse
	}
	return &bridgeFirmwareOperationResponseHandler{
		topic:   "bridge/response/device/ota_update/update",
		service: service,
		handle:  handle,
	}
}

func newBridgeFirmwareAbortResponseHandler(service *firmware.Service) *bridgeFirmwareOperationResponseHandler {
	var handle func([]byte) error
	if service != nil {
		handle = service.HandleAbortResponse
	}
	return &bridgeFirmwareOperationResponseHandler{
		topic:   "bridge/response/device/ota_update/update/abort",
		service: service,
		handle:  handle,
	}
}

// ProcessPayload forwards only its exact response topic when a coordinator is wired.
func (h *bridgeFirmwareOperationResponseHandler) ProcessPayload(id string, _ string, payload []byte) error {
	if id != h.topic || h.handle == nil {
		return nil
	}
	return h.handle(payload)
}
