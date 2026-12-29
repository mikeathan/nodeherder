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
