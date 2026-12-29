package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/internal/automations"
	"node-herder/internal/meshmap"
	"node-herder/internal/services"
	"node-herder/internal/ws"
	"node-herder/models/devices"
	"node-herder/models/logging"
	"node-herder/models/settings"
	"node-herder/utils"
	"strings"
	"time"
)

type handler interface {
	ProcessPayload(id string, connType string, payload []byte) error
}

type bridgeHash struct {
	root      string
	deviceMap map[string]string
}

func newBridgeHash() *bridgeHash {
	return &bridgeHash{root: "", deviceMap: map[string]string{}}
}

type bridgeConfigurationHandler struct {
	ws               ws.EventHub
	registrar        *services.HubRegisterService
	automationEngine automations.Engine
	bridgeHash       *bridgeHash
}

func newBridgeConfigurationHandler(registrar *services.HubRegisterService, engine automations.Engine, ws ws.EventHub) *bridgeConfigurationHandler {
	return &bridgeConfigurationHandler{
		registrar:        registrar,
		automationEngine: engine,
		ws:               ws,
		bridgeHash:       newBridgeHash()}
}

func (b *bridgeConfigurationHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if len(payload) == 0 {
		return nil
	}

	if id != "bridge/devices" {
		return fmt.Errorf("invalid hub configuration topic %s", id)
	}

	h := utils.HashData(payload)
	if b.bridgeHash.root == h {
		utils.LogDebugf("bridge/devices event. Skipping payload not changed")
		return nil
	}

	bridgeInfoList, err := devices.LoadBridgeDevices(payload)
	if err != nil {
		return err
	}

	var updatedDeviceMap map[string]string = make(map[string]string)

	b.registrar.RegisterBridge(bridgeInfoList)
	b.automationEngine.Initialize()

	for _, device := range bridgeInfoList {
		if !device.IsActive() {
			utils.LogInfof("Bridge registration: skipping  %s", device.FriendlyName)

			continue
		}

		// device hashing
		bytes, _ := json.Marshal(device)
		dh := utils.HashData(bytes)
		if dh != b.bridgeHash.deviceMap[device.IeeeAddress] {
			updatedDeviceMap[device.IeeeAddress] = dh
		}
	}

	//
	if b.bridgeHash.root != "" && len(updatedDeviceMap) > 0 {
		ids := make([]string, 0, len(updatedDeviceMap))
		for k := range updatedDeviceMap {
			ids = append(ids, k)
		}
		b.ws.EmitDeviceList(ids)
	}

	// update bridge hash
	for id, hash := range updatedDeviceMap {
		b.bridgeHash.deviceMap[id] = hash
	}
	b.bridgeHash.root = h

	return nil
}

// bridgeInfoHandler consumes Zigbee2MQTT bridge/info as the authoritative
// permit-join state and expiry (permit_join / permit_join_end epoch seconds).
// It updates persisted bridge settings, synchronizes the local active-window
// owner and emits bridgeConfig only on change (spec 158).
type bridgeInfoHandler struct {
	topic     string
	appconfig *settings.AppConfigCache
	ws        ws.EventHub
}

func newBridgeInfoHandler(appconfig *settings.AppConfigCache, eventHub ws.EventHub) *bridgeInfoHandler {
	return &bridgeInfoHandler{topic: "bridge/info", appconfig: appconfig, ws: eventHub}
}

const maxBridgeInfoPayloadBytes = 2 << 20

func (b *bridgeInfoHandler) ProcessPayload(id string, _ string, payload []byte) error {
	if id != b.topic {
		return nil
	}
	if len(payload) == 0 || len(payload) > maxBridgeInfoPayloadBytes {
		return errors.New("bridge/info: payload missing or too large")
	}
	var info struct {
		PermitJoin    *bool    `json:"permit_join"`
		PermitJoinEnd *float64 `json:"permit_join_end"`
	}
	if err := json.Unmarshal(payload, &info); err != nil {
		return fmt.Errorf("bridge/info: decode: %w", err)
	}
	if info.PermitJoin == nil {
		return nil
	}

	active := *info.PermitJoin
	endsAt := ""
	if active && info.PermitJoinEnd != nil {
		// Zigbee2MQTT documents integer epoch seconds, but accept numeric JSON
		// values (for example 1733666394.0) without rejecting the whole info.
		end := time.Unix(int64(*info.PermitJoinEnd), 0).UTC()
		if !end.After(time.Now().UTC()) {
			active = false
		} else {
			endsAt = end.Format(time.RFC3339)
		}
	}
	if b.ws != nil && b.ws.Context() != nil {
		b.ws.Context().SyncPermitJoin(active)
	}
	if b.appconfig == nil {
		return nil
	}
	current, err := b.appconfig.LoadBridgeConfig()
	if err != nil {
		return fmt.Errorf("bridge/info: load bridge config: %w", err)
	}
	if current != nil && current.PermitJoin == active && current.PermitJoinEndsAt == endsAt {
		return nil
	}
	if err := b.appconfig.SaveBridgePermitJoinState(active, endsAt); err != nil {
		return fmt.Errorf("bridge/info: save bridge config: %w", err)
	}
	if b.ws != nil {
		b.ws.EmitBridgeConfig()
	}
	return nil
}

type bridgeDeviceRemoveResponseHandler struct {
	topic        string
	ws           ws.EventHub
	removeDevice func(string) error
}

func newBridgeDeviceRemoveResponseHandler(removeDevice func(string) error, ws ws.EventHub) *bridgeDeviceRemoveResponseHandler {
	return &bridgeDeviceRemoveResponseHandler{topic: "bridge/response/device/remove", removeDevice: removeDevice, ws: ws}
}

func (b *bridgeDeviceRemoveResponseHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}
	resp, err := decodeBridgeResponse[bridgeDeviceResponseData](b.topic, payload)
	if err != nil {
		return err
	}
	if resp.Status != "ok" {
		return broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, resp.Error)
	}
	if resp.Data.ID == "" {
		return fmt.Errorf("%s: missing device id", b.topic)
	}
	if err := b.removeDevice(resp.Data.ID); err != nil {
		notifyErr := broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, fmt.Sprintf("Device %s failed to remove from store", resp.Data.ID))
		return errors.Join(fmt.Errorf("%s: remove device: %w", b.topic, err), notifyErr)
	}
	return broadcastBridgeResult(b.ws, b.topic, ws.OperationSuccess, fmt.Sprintf("Device %s removed", resp.Data.ID))
}

type bridgeDeviceInterviewResponseHandler struct {
	topic string
	ws    ws.EventHub
}

func newBridgeDeviceInterviewResponseHandler(ws ws.EventHub) *bridgeDeviceInterviewResponseHandler {
	return &bridgeDeviceInterviewResponseHandler{topic: "bridge/response/device/interview", ws: ws}
}

func (b *bridgeDeviceInterviewResponseHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}
	resp, err := decodeBridgeResponse[bridgeDeviceResponseData](b.topic, payload)
	if err != nil {
		return err
	}
	if resp.Status != "ok" {
		return broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, resp.Error)
	}
	if resp.Data.ID == "" {
		return fmt.Errorf("%s: missing device id", b.topic)
	}
	return broadcastBridgeResult(b.ws, b.topic, ws.OperationSuccess, fmt.Sprintf("Device %s interview successful", resp.Data.ID))
}

type bridgePermitJoinResponseHandler struct {
	topic string
	ws    ws.EventHub
}

func newBridgePermitJoinResponseHandler(ws ws.EventHub) *bridgePermitJoinResponseHandler {

	return &bridgePermitJoinResponseHandler{topic: "bridge/response/permit_join", ws: ws}
}

func (b *bridgePermitJoinResponseHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}
	// Permit-join confirmation is correlated by transaction, not response data.
	resp, err := decodeBridgeResponse[json.RawMessage](b.topic, payload)
	if err != nil {
		return err
	}
	if resp.Status != "ok" {
		return broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, resp.Error)
	}
	if resp.Transaction == "" {
		return nil
	}
	if err := b.ws.Context().Process(resp.Transaction); err != nil {
		notifyErr := broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, fmt.Sprintf("error starting permit join %s", err.Error()))
		return errors.Join(fmt.Errorf("%s: process transaction: %w", b.topic, err), notifyErr)
	}
	return nil
}

type bridgeDeviceRenameResponseHandler struct {
	topic string
	ws    ws.EventHub
}

func newBridgeDeviceRenameResponseHandler(ws ws.EventHub) *bridgeDeviceRenameResponseHandler {
	return &bridgeDeviceRenameResponseHandler{topic: "bridge/response/device/rename", ws: ws}
}

type bridgeNetworkMapResponseHandler struct {
	topic   string
	service *meshmap.Service
}

func newBridgeNetworkMapResponseHandler(service *meshmap.Service) *bridgeNetworkMapResponseHandler {
	return &bridgeNetworkMapResponseHandler{topic: "bridge/response/networkmap", service: service}
}

// ProcessPayload hands one raw bridge map response to the mesh map service.
// The service validates/bounds the payload and records a bounded failure category;
// the returned error is already sanitized and never contains payload text.
func (b *bridgeNetworkMapResponseHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}
	if b.service == nil {
		return nil
	}
	if err := b.service.HandleResponse(payload); err != nil {
		utils.LogWarnf("zigbee network map response rejected: %v", err)
		return err
	}
	return nil
}

type BridgeResponse struct {
	Data        map[string]interface{} `json:"data"`
	Status      string                 `json:"status"`
	Error       string                 `json:"error"`
	Transaction string                 `json:"transaction"`
}

func NewBridgeResponse() *BridgeResponse {
	return &BridgeResponse{
		Data:        map[string]interface{}{},
		Status:      "",
		Error:       "",
		Transaction: "",
	}
}

type bridgeLoggingResponse struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

func (b *bridgeDeviceRenameResponseHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}
	resp, err := decodeBridgeResponse[bridgeRenameResponseData](b.topic, payload)
	if err != nil {
		return err
	}
	if resp.Status != "ok" {
		// Preserve the existing rename failure notification payload.
		return broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, resp.Status)
	}
	if resp.Data.From == "" || resp.Data.To == "" {
		return fmt.Errorf("%s: missing rename from or to", b.topic)
	}
	if err := b.ws.EmitDevice(resp.Data.To); err != nil {
		return fmt.Errorf("%s: emit renamed device: %w", b.topic, err)
	}
	return nil
}

type bridgeLoggingHandler struct {
	ws    ws.EventHub
	topic string
}

func newBridgeLoggingHandler(ws ws.EventHub) *bridgeLoggingHandler {
	return &bridgeLoggingHandler{topic: "bridge/logging", ws: ws}
}

func (b *bridgeLoggingHandler) ProcessPayload(id string, connType string, payload []byte) error {
	if !strings.HasPrefix(id, b.topic) {
		return nil
	}

	var resp bridgeLoggingResponse
	err := json.Unmarshal(payload, &resp)
	if err != nil {
		return err
	}

	if resp.Level == logging.LogLevelError {
		err := broadcastBridgeResult(b.ws, b.topic, ws.OperationFailed, resp.Message)
		utils.LogError(resp.Message)
		return err
	}

	return nil
}

type deviceHandler struct {
	deviceProcessor *services.DeviceProcessor
}

func newDeviceHandler(deviceProcessor *services.DeviceProcessor) *deviceHandler {

	return &deviceHandler{
		deviceProcessor: deviceProcessor,
	}
}

func (c *deviceHandler) ProcessPayload(friendlyName string, connType string, payload []byte) error {

	dataMap, err := convertToMap(payload)
	if err != nil {
		return fmt.Errorf("device payload: %w", err)
	}

	return c.deviceProcessor.CreateOrUpdateDevice(friendlyName, connType, dataMap)
}

// deviceAvailabilityHandler validates one Zigbee2MQTT per-device availability frame and
// delegates the liveness decision to the device processor. It never handles state reports.
type deviceAvailabilityHandler struct {
	friendlyName    string
	deviceProcessor *services.DeviceProcessor
}

func newDeviceAvailabilityHandler(friendlyName string, processor *services.DeviceProcessor) *deviceAvailabilityHandler {
	return &deviceAvailabilityHandler{friendlyName: friendlyName, deviceProcessor: processor}
}

func (h *deviceAvailabilityHandler) ProcessPayload(id string, _ string, payload []byte) error {
	if id != h.friendlyName+"/availability" {
		return fmt.Errorf("invalid availability topic %s", id)
	}
	availability, err := devices.ParseReportedAvailability(payload)
	if err != nil {
		return fmt.Errorf("device availability payload: %w", err)
	}
	if err := h.deviceProcessor.ApplyDeviceAvailability(h.friendlyName, availability); err != nil {
		return fmt.Errorf("apply device availability: %w", err)
	}
	return nil
}
