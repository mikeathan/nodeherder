package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"node-herder/internal/automations"
	"node-herder/internal/firmware"
	"node-herder/internal/lanes"
	mcpserver "node-herder/internal/mcp/server"
	"node-herder/internal/meshmap"
	metrics "node-herder/internal/metrics/domain"
	"node-herder/internal/mqtt"
	"node-herder/internal/notify"
	"node-herder/internal/services"
	"node-herder/internal/spatial"
	"node-herder/internal/spatialhistory"
	"node-herder/internal/ws"
	automationmodels "node-herder/models/automations"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/hub"
	"node-herder/models/settings"
	"node-herder/store"
	"node-herder/utils/storage"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"node-herder/utils"
)

var (
	ErrorEmptyPayload = fmt.Errorf("empty payload")
)

// maxAutomationIDLength bounds an automation/device id accepted from the wire.
const maxAutomationIDLength = 256

// maxAutomationErrorLength bounds an automation error echoed to the browser.
const maxAutomationErrorLength = 300

// boundedAutomationError prefixes a bounded diagnostic without exposing an
// unbounded storage/provider path. The full error stays in the server log.
func boundedAutomationError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, err.Error())
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > maxAutomationErrorLength {
		text = string(runes[:maxAutomationErrorLength])
	}
	return fmt.Errorf("%s: %s", prefix, text)
}

// automationIDFromPayload decodes the `automationId` field used by history
// requests/stores without accepting an oversized identifier.
func automationIDFromPayload(p interface{}) (string, error) {
	bytes, err := json.Marshal(p)
	if err != nil {
		return "", errors.New("invalid automation identifier")
	}
	var req struct {
		AutomationID string `json:"automationId"`
	}
	if err := json.Unmarshal(bytes, &req); err != nil {
		return "", errors.New("invalid automation identifier")
	}
	if req.AutomationID == "" || len(req.AutomationID) > maxAutomationIDLength {
		return "", errors.New("invalid automation identifier")
	}
	return req.AutomationID, nil
}

const (
	// integrationLaneCapacity bounds queued publication evaluations per integration instance.
	integrationLaneCapacity = 64
	// ingressKey is the single lane that receives every message in arrival order.
	ingressKey = "ingress"
	// bridgeKey is the lane shared by all bridge/* topics, preserving their order.
	bridgeKey = "bridge"
	// ingressCapacity bounds messages awaiting routing; routing is a map lookup and
	// a non-blocking submit, so this lane drains far faster than device lanes.
	ingressCapacity = 10 * lanes.DefaultCapacity
	// laneShutdownTimeout bounds draining the lanes when the hub context ends.
	laneShutdownTimeout = 5 * time.Second
)

// laneRunner runs work in per-key FIFO order (implemented by *lanes.Executor).
type laneRunner interface {
	Submit(key string, task func()) error
	Do(ctx context.Context, key string, fn func() error) error
	Shutdown(ctx context.Context) error
	Stats() lanes.Stats
}

type HubController struct {
	eventHub                                 ws.EventHub
	mqtt                                     mqtt.MqttClient
	store                                    store.AppStore
	ingress                                  laneRunner
	deviceLanes                              laneRunner
	responseHandlers                         map[string]handler // owned by the ingress lane
	DeviceAvailabilityTimeoutOverrideInHours int
	automationEngine                         automations.Engine
	runHistory                               *automations.RunHistory
	automationHistoryStore                   *automations.RunHistoryStore
	registrar                                *services.HubRegisterService
	ctx                                      context.Context
	getDeviceProcessor                       func() *services.DeviceProcessor
	automationHandlers                       []automations.AutomationHandler
	automationNotifier                       automations.NotificationSender
	automationIntegrationSignals             automations.IntegrationSignalSource
	// integrationLanes serializes committed publication evaluation per integration instance and
	// bounds backlog away from provider workers and device/MQTT lanes.
	integrationLanes *lanes.Executor
	mcpServer        mcpserver.MCPStatusProvider
	presenceEngine   atomic.Pointer[spatial.Engine]
	spatialRecorder  atomic.Pointer[spatialhistory.Recorder]
	meshMap          *meshmap.Service
	firmware         *firmware.Service
	deviceAlerts     DeviceAlertObserver
	shutdownOnce     sync.Once
	shutdownDone     chan struct{}
}
type HubControllerOption func(*HubController)

// DeviceAlertObserver receives accepted device snapshots for outbound device
// attention alerts (spec 134). Observe must be non-blocking; Forget clears
// memory-only episode state without sending messages.
type DeviceAlertObserver interface {
	Observe(obs notify.DeviceObservation)
	Forget(deviceID string)
}

// WithDeviceAlertObserver wires the optional device alert watcher (spec 134).
// A nil observer disables device alert evaluation.
func WithDeviceAlertObserver(observer DeviceAlertObserver) HubControllerOption {
	return func(h *HubController) {
		h.deviceAlerts = observer
	}
}

func WithContext(ctx context.Context) HubControllerOption {
	return func(h *HubController) {
		h.ctx = ctx
	}
}
func WithAutomationHandlers(handlers []automations.AutomationHandler) HubControllerOption {
	return func(h *HubController) {
		h.automationHandlers = handlers
	}
}

// WithAutomationNotifier injects the outbound-notification sender the
// automation engine binds into notify actions at publish (spec 105).
func WithAutomationNotifier(sender automations.NotificationSender) HubControllerOption {
	return func(h *HubController) {
		h.automationNotifier = sender
	}
}

// WithAutomationIntegrationSignals injects the runtime signal reader used by automation
// integration triggers, conditions and notification placeholders (spec 131).
func WithAutomationIntegrationSignals(source automations.IntegrationSignalSource) HubControllerOption {
	return func(h *HubController) {
		h.automationIntegrationSignals = source
	}
}

// WithSpatialRecorder injects the historical recorder owned by the hub composition root.
func WithSpatialRecorder(recorder *spatialhistory.Recorder) HubControllerOption {
	return func(h *HubController) {
		if recorder != nil {
			h.spatialRecorder.Store(recorder)
		}
	}
}

// WithAutomationHistoryStore injects the persisted automation run-history database
// opened by the composition root. Without it the controller keeps history in memory.
func WithAutomationHistoryStore(store *automations.RunHistoryStore) HubControllerOption {
	return func(h *HubController) {
		h.automationHistoryStore = store
	}
}

// WithMeshMap injects the in-memory Zigbee mesh map service.
func WithMeshMap(service *meshmap.Service) HubControllerOption {
	return func(h *HubController) {
		h.meshMap = service
	}
}

// WithFirmware injects the Zigbee2MQTT OTA check coordinator (spec 156).
func WithFirmware(service *firmware.Service) HubControllerOption {
	return func(h *HubController) {
		h.firmware = service
	}
}

// WithMCPServer injects the MCP status provider when present.
func WithMCPServer(mcp mcpserver.MCPStatusProvider) HubControllerOption {
	return func(h *HubController) {
		h.mcpServer = mcp
	}
}

// SetProviderCommands connects UI and automation commands to the active provider manager.
func (h *HubController) SetProviderCommands(commands services.ProviderCommands) {
	h.registrar.SetProviderCommands(commands)
}

func RegisterHubController(eventHub ws.EventHub, store store.AppStore, mqtt mqtt.MqttClient, options ...HubControllerOption) *HubController {
	h := &HubController{
		eventHub:                                 eventHub,
		store:                                    store,
		mqtt:                                     mqtt,
		responseHandlers:                         map[string]handler{},
		DeviceAvailabilityTimeoutOverrideInHours: 24,
		ctx:                                      context.Background(),
		shutdownDone:                             make(chan struct{}),
	}

	for _, option := range options {
		option(h)
	}

	// Defaults carry the hub context (so sun timers stop on shutdown). The
	// production composition root overrides these with a location-backed sun
	// handler; harnesses without one simply never arm sun triggers. Applied
	// after options so WithContext is honoured before the handler is built.
	if len(h.automationHandlers) == 0 {
		h.automationHandlers = automations.DefaultAutomationHandlers(h.ctx)
	}

	h.registrar = services.NewHubRegisterService(store, eventHub, 3600) // 3600 - is not used!!!!!!!!!!!!!!!!
	historyOpts := []automations.RunHistoryOption{automations.WithRunHistoryObserver(func(run automations.AutomationRun) {
		if err := eventHub.Broadcast(ws.AutomationRun, run); err != nil {
			utils.LogErrorf("broadcast automation run failed: %v", err)
		}
	})}
	if h.automationHistoryStore != nil {
		persisted, err := automations.NewPersistentRunHistory(h.automationHistoryStore, historyOpts...)
		if err != nil {
			// Persistence is observational; a corrupt/unopenable file must not prevent
			// automation evaluation or startup. Fall back to in-memory history.
			utils.LogErrorf("automation run history persistence disabled: %v", err)
			_ = h.automationHistoryStore.Close()
			h.automationHistoryStore = nil
			h.runHistory = automations.NewRunHistory(historyOpts...)
		} else {
			h.runHistory = persisted
		}
	} else {
		h.runHistory = automations.NewRunHistory(historyOpts...)
	}
	h.automationEngine = automations.NewEngine(h.automationHandlers, h.registrar, mqtt,
		automations.WithNotifier(h.automationNotifier), automations.WithRunHistory(h.runHistory),
		automations.WithIntegrationSignals(h.automationIntegrationSignals))

	// Messages are routed on one ordered ingress lane, then handled on a lane per
	// device topic (all bridge topics share one), so each device's messages are
	// processed one at a time in arrival order while devices run concurrently.
	h.ingress = lanes.New(lanes.WithName("ingress"), lanes.WithCapacity(ingressCapacity))
	h.deviceLanes = lanes.New(lanes.WithName("device lanes"))
	h.integrationLanes = lanes.New(lanes.WithName("integration automations"), lanes.WithCapacity(integrationLaneCapacity))
	context.AfterFunc(h.ctx, h.shutdownLanes)

	h.registerEventHubEvents()

	h.mqtt.OnMessageHandler(func(id string, payload []byte) {
		if err := h.Ingest(id, payload, "mqtt"); err != nil {
			utils.LogErrorf("mqtt message %s not accepted: %v", id, err)
		}
	})
	// MQTT clients that expose the dedicated availability callback receive
	// <base>/<known-friendly-name>/availability frames here. Older fakes and clients
	// without it keep state-only behavior; no availability message reaches Ingest.
	if availabilityMqtt, ok := h.mqtt.(interface {
		OnDeviceAvailabilityHandler(func(deviceName string, payload []byte))
	}); ok {
		availabilityMqtt.OnDeviceAvailabilityHandler(func(friendlyName string, payload []byte) {
			if err := h.IngestDeviceAvailability(friendlyName, payload); err != nil {
				utils.LogErrorf("mqtt availability %s not accepted: %v", friendlyName, err)
			}
		})
	}

	//
	var once sync.Once
	var deviceProcessor *services.DeviceProcessor
	h.getDeviceProcessor = func() *services.DeviceProcessor {
		once.Do(func() {
			deviceProcessor = h.createDeviceProcessor()
		})
		return deviceProcessor
	}

	// Connect returns without waiting for the broker; every (re)connect resubscribes
	// bridge/devices, whose retained message carries the device list.
	err := h.mqtt.Connect()
	if err != nil {
		utils.LogErrorf("Failed to connect to MQTT broker: %v", err)
		// Join the persistent recorder's flush worker and release its owned
		// store before returning nil; the caller must not close it again.
		h.shutdownLanes()
		return nil
	}
	return h
}

// hubLocationsEqual compares two picked places for the reload decision:
// labels and coordinates must both match (nil means unset on either side).
func hubLocationsEqual(a, b *settings.HubLocationConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Label == b.Label && a.Latitude == b.Latitude && a.Longitude == b.Longitude
}

func (h *HubController) registerEventHubEvents() {
	appconfig := h.store.AppConfig()

	h.eventHub.OnLoadAppConfig(func() (interface{}, error) {

		cfg, err := appconfig.LoadAppConfig()
		if err != nil {
			return nil, err
		}

		return cfg, nil
	})

	h.eventHub.OnLoadBridgeConfig(func() (interface{}, error) {
		return appconfig.LoadBridgeConfig()
	})

	h.eventHub.OnSaveHistoryConfig(func(p interface{}) error {
		req := &settings.HistoryConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)

		if err != nil {
			return fmt.Errorf("OnSaveAppOnSaveHistoryConfigConfig failed. Invalid payload type : %v ", err.Error())
		}

		_, err = appconfig.SaveHistoryConfig(req)
		return err
	})

	h.eventHub.OnSaveHubSettings(func(p interface{}) (interface{}, error) {
		req := &settings.HubSettings{}
		// The WS envelope may deliver the payload as a JSON string or a decoded map;
		// accept both so the save path does not depend on how the frame was encoded.
		var encoded []byte
		if text, ok := p.(string); ok {
			encoded = []byte(text)
		} else {
			var err error
			if encoded, err = json.Marshal(p); err != nil {
				return nil, errors.New("save hub settings failed. Invalid payload type")
			}
		}
		if err := json.Unmarshal(encoded, req); err != nil {
			return nil, errors.New("save hub settings failed. Invalid payload type")
		}

		previousTimezone := appconfig.HubTimezone()
		previousLocation := appconfig.HubLocation()
		cfg, err := appconfig.SaveHubSettings(req.Timezone, req.BaseTopic, req.Location)
		if err != nil {
			return nil, err
		}
		// The scheduler is not a settings Task; rebase its jobs only when the zone
		// or the picked hub place changed (sun timers recompute from both).
		// A base-topic-only save must not reload every automation.
		if cfg.Hub.Timezone != previousTimezone || !hubLocationsEqual(previousLocation, cfg.Hub.Location) {
			automations.SetScheduleTimezone(cfg.Hub.Timezone)
			h.automationEngine.Initialize()
		}
		utils.LogInfof("Hub settings updated: timezone=%s, mqtt base topic=%s", cfg.Hub.Timezone, cfg.MQTT.BaseTopic)
		return cfg, nil
	})

	h.eventHub.OnSaveDeviceConfigOverride(func(p interface{}) error {
		req := &settings.DeviceConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)

		if err != nil {
			return fmt.Errorf("OnSaveDeviceConfigOverride failed. Invalid payload type : %v ", err.Error())
		}

		return appconfig.SetDeviceConfigOverrides(req)
	})

	h.eventHub.OnDeleteDeviceConfigOverride((func(p interface{}) error {
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			return fmt.Errorf("OnDeleteDeviceConfigOverrides failed. Invalid payload type : %v ", err.Error())
		}

		id, ok := payload["id"].(string)
		if !ok {
			return fmt.Errorf("OnDeleteDeviceConfigOverrides failed. Invalid payload type missing group id")
		}

		return appconfig.DeleteDeviceConfigOverrides(id)
	}))

	h.eventHub.OnSaveDeviceConfigDefaults(func(p interface{}) error {
		req := &settings.DeviceConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnSaveDeviceConfigDefaults failed. Invalid payload type : %v ", err.Error())
		}

		return appconfig.SetDeviceConfigDefaults(req)
	})

	h.eventHub.OnSaveDashboardGroup(func(payload interface{}) error {
		req := &settings.DashboardGroup{}
		bytes, _ := json.Marshal(payload)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnSaveDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		// validate request
		for id := range req.DeviceGroup {
			_, err := h.registrar.LookupById(id)
			if err != nil {
				utils.LogErrorf("OnSaveDashboardGroup. Deleting invalid expose id : %v ", err.Error())
				delete(req.DeviceGroup, id)
			}
		}

		return appconfig.SaveDashboardGroup(req)
	})

	h.eventHub.OnRenameDashboardGroup(func(p interface{}) (interface{}, error) {

		req := devices.DashboardGroupRenameRequest{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return nil, fmt.Errorf("OnRenameDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		return appconfig.RenameDashboardGroup(req.OldName, req.NewName)
	})

	h.eventHub.OnDeleteDashboardGroup(func(p interface{}) error {
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			return fmt.Errorf("OnDeleteDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		id, ok := payload["groupName"].(string)
		if !ok {
			return fmt.Errorf("OnDeleteDashboardGroup failed. Invalid payload type missing group id")
		}
		return appconfig.DeleteDashboardGroup(id)
	})

	h.eventHub.OnImportDashboardGroups(func(payload interface{}) error {
		req := make(map[string]*settings.DashboardGroup)
		bytes, _ := json.Marshal(payload)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnImportDashboardGroups failed. Invalid payload type : %v ", err.Error())
		}

		return appconfig.ImportDashboardGroups(req)
	})

	h.eventHub.OnLoadDashboardGroups(func() (interface{}, error) {
		appConfig, err := appconfig.LoadAppConfig()
		if err != nil {
			return nil, err
		}

		return appConfig.Hub.DashboardGroups, nil
	})

	h.eventHub.OnLoadAutomations(func() interface{} {
		return h.automationEngine.GetInventory()
	})

	h.eventHub.OnLoadDevices(func() interface{} {
		devs, _ := h.store.AllDevices()
		return devs
	})

	h.eventHub.OnLoadMetrics(func(p interface{}) (interface{}, error) {

		req := metrics.LoadDeviceMetricsRequest{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)

		if err != nil {
			utils.LogErrorf("LoadDeviceMetricsRequest failed. Invalid payload type : %v ", err.Error())
			return nil, fmt.Errorf("LoadDeviceMetricsRequest failed. Invalid payload type : %v ", err.Error())
		}

		utils.LogDebugf("OnLoadMetrics: request id=%s from=%d to=%d", req.Id, req.From, req.To)

		device, err := h.registrar.LookupById(req.Id)
		if err != nil {
			utils.LogErrorf("LoadDeviceMetricsRequest failed. Device %s not found : %v", req.Id, err.Error())
			return nil, fmt.Errorf("LoadDeviceMetricsRequest failed. Device %s not found", req.Id)
		}

		utils.LogDebugf("OnLoadMetrics: device found id=%s friendlyName=%s exposeCount=%d", device.Id, device.GetFriendlyName(), device.ExposeCount())

		from := time.Unix(req.From, 0).UTC()
		to := time.Unix(req.To, 0).UTC()
		return h.store.ViewMetrics(device, from, to)
	})

	h.eventHub.OnLoadDeviceList(func(ids []string) interface{} {
		devs, _ := h.store.FindDeviceByIds(ids)
		return devs
	})

	h.eventHub.OnLoadDevice(func(name string) (interface{}, error) {
		return h.registrar.LookupByName(name)
	})

	h.eventHub.OnDeviceSetValue(func(p interface{}) error {
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			return errors.New("set device value failed. Invalid payload type")
		}

		id, ok := payload["id"].(string)
		if !ok || id == "" {
			return errors.New("device id is required")
		}

		device, err := h.registrar.LookupById(id)
		if err != nil {
			return fmt.Errorf("device %s not found", id)
		}

		name, ok := payload["name"].(string)
		if !ok || name == "" {
			return errors.New("device field is required")
		}
		expose, exists := device.GetExpose(name)
		if !exists || (expose.AccessMode != bridge.WriteAccessMode && expose.AccessMode != bridge.ReadWriteAccessMode) {
			return fmt.Errorf("device field %q is not writable", name)
		}
		value, exists := payload["value"]
		if !exists || (value == nil && device.Provider == "") {
			return errors.New("device value is required")
		}
		// Use the hub policy shared with the browser. A report remains evidence;
		// routine cached configuration echoes no longer force observation broadcasts.
		expose.Data.ExpectReportUntil(time.Now().Add(appconfig.GetDeviceConfigCache().GetCommandConfirmationTimeout(id)))
		if device.Provider != "" {
			ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
			defer cancel()
			if err := h.registrar.SendProviderCommand(ctx, id, name, value); err != nil {
				expose.Data.ExpectReportUntil(time.Time{})
				return err
			}
			return nil
		}
		msg := map[string]any{
			name: value,
		}

		json, _ := json.Marshal(msg)
		action := fmt.Sprintf("%s/set", device.GetFriendlyName())
		h.mqtt.Publish(action, json)

		return nil
	})

	h.eventHub.OnDeviceRename(func(p interface{}) error {
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			return errors.New("device rename failed. Invalid payload type")
		}

		json, _ := json.Marshal(payload)
		h.mqtt.Publish("bridge/request/device/rename", json)
		return nil
	})

	h.eventHub.OnDeviceRemove(func(p interface{}) error {

		req := devices.DeviceRemoveRequest{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return errors.New("device remove failed. Invalid payload type")
		}

		json, _ := json.Marshal(p)
		h.mqtt.Publish("bridge/request/device/remove", json)
		return nil
	})

	h.eventHub.OnDeviceInterview(func(p interface{}) error {
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			return errors.New("device interview failed. Invalid payload type")
		}

		json, _ := json.Marshal(payload)
		h.mqtt.Publish("bridge/request/device/interview", json)
		return nil
	})

	h.eventHub.OnBridgePermitJoin(func(p interface{}) error {
		req := settings.BridgeConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)

		if err != nil {
			return errors.New("permit join failed. Invalid payload type")
		}
		if req.TimeExpireAt == nil || req.TimeExpireAt.Value > 254 || req.TimeExpireAt.Value < 0 {
			return errors.New("permit join failed. Invalid timeout. (Max 254 seconds)")
		}

		f := func(value bool) error {
			endsAt := ""
			if value && req.TimeExpireAt != nil {
				endsAt = time.Now().UTC().Add(req.TimeExpireAt.Duration()).Format(time.RFC3339)
			}
			err := appconfig.SaveBridgePermitJoinState(value, endsAt)
			if err != nil {
				return err
			}

			// emit bridgeConfig back to clients
			h.eventHub.EmitBridgeConfig()
			return nil
		}

		mqttReq := hub.NewBridgePermitJoinRequest(&req, f)
		h.eventHub.Context().Enqueue(mqttReq)

		json, _ := json.Marshal(mqttReq)
		h.mqtt.Publish("bridge/request/permit_join", json)

		return nil
	})

	h.eventHub.OnDeleteAutomationTrigger(func(p interface{}) (interface{}, error) {

		// todo:see if we can cast p to string and then to bytes
		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			return nil, errors.New("delete automation trigger failed. Invalid payload type")
		}

		automationId := payload["automationId"].(string)
		triggerId, err := strconv.Atoi(fmt.Sprint(payload["triggerId"]))
		if err != nil {
			return nil, fmt.Errorf("delete automation trigger failed. Invalid triggerId type  %s", err.Error())
		}
		err = h.automationEngine.DeleteTrigger(automationId, triggerId)
		if err != nil {
			return nil, err
		}

		return h.automationEngine.Load(automationId)
	})

	h.eventHub.OnSaveAutomation(func(p interface{}) (interface{}, error) {

		bytes, _ := json.Marshal(p)
		serializer := automations.NewAutomationSerialiser()
		automation, err := serializer.Unmarshal(bytes)
		if err != nil {
			utils.LogErrorf("Save automation failed. Invalid payload type: %s", err.Error())
			return nil, errors.New("save automation failed. Invalid payload type")
		}

		err = h.automationEngine.Add(automation)
		if err != nil {
			return nil, boundedAutomationError("save automation failed", err)
		}

		// NOTE: Do NOT trigger automation on save. The automation will
		// naturally run on the next genuine device state change from MQTT.
		// Triggering here causes a feedback loop: save → action → MQTT publish
		// → bounce-back → device update → re-trigger → action → …
		return h.automationEngine.GetInventory(), nil
	})

	h.eventHub.OnDeleteAutomation(func(p interface{}) (interface{}, error) {

		// todo:see if we can cast p to string and then to bytes

		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			utils.LogErrorf("Delete automation failed. Invalid payload type")
			return nil, errors.New("delete automation failed. Invalid payload payload type")
		}
		id, ok := payload["id"].(string)
		if !ok {
			utils.LogErrorf("Delete automation failed. Invalid payload type")
			return nil, errors.New("delete automation failed. Invalid payload payload type")
		}

		err = h.automationEngine.Delete(id)
		if err != nil {
			return nil, fmt.Errorf("delete automation failed. %s", err.Error())
		}

		return h.automationEngine.GetInventory(), nil
	})

	h.eventHub.OnLoadAutomationHistory(func(p interface{}) (interface{}, error) {
		id, err := automationIDFromPayload(p)
		if err != nil {
			return nil, err
		}
		records, generation := h.automationEngine.HistorySnapshot(id)
		return automations.AutomationHistory{AutomationID: id, Records: records, Generation: generation}, nil
	})

	h.eventHub.OnClearAutomationHistory(func(p interface{}) (interface{}, error) {
		id, err := automationIDFromPayload(p)
		if err != nil {
			return nil, err
		}
		records, generation, clearedThrough, err := h.automationEngine.ClearHistorySnapshot(id)
		if err != nil {
			utils.LogErrorf("clear automation history %s failed: %v", id, err)
			return nil, errors.New("could not clear automation history")
		}
		return automations.AutomationHistory{
			AutomationID:   id,
			Records:        records,
			Generation:     generation,
			Cleared:        true,
			ClearedThrough: clearedThrough,
		}, nil
	})

	h.eventHub.OnRetargetAutomation(func(p interface{}) (interface{}, error) {
		bytes, err := json.Marshal(p)
		if err != nil {
			return nil, errors.New("re-target automation failed. Invalid payload type")
		}
		var req struct {
			FromID     string          `json:"fromId"`
			Automation json.RawMessage `json:"automation"`
		}
		if err := json.Unmarshal(bytes, &req); err != nil {
			return nil, errors.New("re-target automation failed. Invalid payload type")
		}
		if req.FromID == "" || len(req.FromID) > maxAutomationIDLength || len(req.Automation) == 0 {
			return nil, errors.New("re-target automation failed. Invalid source or recipe")
		}
		serializer := automations.NewAutomationSerialiser()
		automation, err := serializer.Unmarshal(req.Automation)
		if err != nil {
			return nil, errors.New("re-target automation failed. Invalid recipe")
		}
		if err := h.automationEngine.Retarget(req.FromID, automation); err != nil {
			utils.LogErrorf("re-target automation %s failed: %v", req.FromID, err)
			return nil, boundedAutomationError("re-target automation failed", err)
		}
		return h.automationEngine.GetInventory(), nil
	})

	h.eventHub.OnSaveLoggerConfig(func(p interface{}) error {
		req := &settings.LoggerConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return errors.New("enable remote logger failed. Invalid payload type")
		}

		_, err = appconfig.SaveLoggerConfig(req)
		if err != nil {
			return err
		}

		utils.SetLogLevel(req.Level)
		utils.LogInfof("Remote logger enabled: %v, level: %s", req.EnableRemoteLogger, req.Level)
		return nil
	})

	h.eventHub.OnSaveAssistantConfig(func(p interface{}) error {
		req := &settings.AssistantConfig{}
		bytes, _ := json.Marshal(p)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return errors.New("save assistant config failed. Invalid payload type")
		}

		_, err = appconfig.SaveAssistantConfig(req)
		if err != nil {
			return err
		}

		utils.LogInfof("Assistant config updated: Url=%s", req.Url)
		return nil
	})

	if h.mcpServer == nil {
		return
	}

	// MCP status events
	h.eventHub.OnLoadMCPStatus(func() (interface{}, error) {
		return h.mcpServer.Status(), nil
	})

	h.eventHub.OnRestartMCP(func() (interface{}, error) {
		utils.LogInfo("MCP server restart requested via settings UI")
		if err := h.mcpServer.Restart(); err != nil {
			return nil, err
		}
		return h.mcpServer.Status(), nil
	})

	h.eventHub.OnStopMCP(func() (interface{}, error) {
		utils.LogInfo("MCP server stop requested via settings UI")
		if err := h.mcpServer.Stop(); err != nil {
			return nil, err
		}
		_, err := appconfig.SaveMCPConfig(&settings.MCPConfig{Enabled: false})
		if err != nil {
			return nil, err
		}
		return h.mcpServer.Status(), nil
	})

	h.eventHub.OnStartMCP(func() (interface{}, error) {
		utils.LogInfo("MCP server start requested via settings UI")
		if err := h.mcpServer.Start(); err != nil {
			return nil, err
		}
		_, err := appconfig.SaveMCPConfig(&settings.MCPConfig{Enabled: true})
		if err != nil {
			return nil, err
		}
		return h.mcpServer.Status(), nil
	})

	h.mcpServer.SetOnStatusChange(func() {
		h.eventHub.Broadcast(ws.MCPStatus, h.mcpServer.Status())
	})
}

// we only use that to override the default automation storage, lame but we cant easily refactor as weget alot of cyclic dependencies
func (h *HubController) WithAutomationStorage(storage storage.Storage[automations.Automation]) {
	h.automationEngine.WithStorage(storage)
}

// ReloadAutomations re-reads the configured automation storage. Production
// reloads on bridge registration; harnesses use this after replacing storage.
func (h *HubController) ReloadAutomations() {
	h.automationEngine.Initialize()
}

// AutomationsInitialized reports whether the automation engine has completed a
// storage reload. Harnesses use it to wait for bridge-triggered initialization
// running on the separate bridge lane before invoking manual automation actions.
func (h *HubController) AutomationsInitialized() bool {
	return h != nil && h.automationEngine != nil && h.automationEngine.Initialized()
}

// ClearAutomationHistory removes one automation's run records.
// Harnesses use it to isolate browser cases; the UI uses the WS clear request.
func (h *HubController) ClearAutomationHistory(id string) {
	if err := h.automationEngine.ClearHistory(id); err != nil {
		utils.LogErrorf("clear automation history %s failed: %v", id, err)
	}
}

// AutomationHistoryTotals reports all retained run records and automations,
// including recipes omitted from the current inventory.
func (h *HubController) AutomationHistoryTotals() (runs, automations int) {
	return h.automationEngine.HistoryTotals()
}

// ClearAllAutomationHistory removes every automation's retained run history,
// persists the reset, and broadcasts the new generations so open history views
// converge. It never changes recipes or enabled state.
func (h *HubController) ClearAllAutomationHistory() (automations.AutomationHistoryClearResult, error) {
	result, err := h.automationEngine.ClearAllHistorySnapshot()
	if err != nil {
		return result, err
	}
	if h.eventHub != nil {
		if broadcastErr := h.eventHub.Broadcast(ws.AutomationHistoryCleared, result); broadcastErr != nil {
			utils.LogWarnf("broadcast automation history clear failed: %v", broadcastErr)
		}
	}
	return result, nil
}

// AutomationHistory returns the run-history recorder owned by this controller.
// It is the backup snapshotter when persistent history is active.
func (h *HubController) AutomationHistory() *automations.RunHistory {
	return h.runHistory
}

// AutomationHistoryStore returns the active persistent run-history store, or nil
// when history is in memory (or persistence was unavailable at startup).
func (h *HubController) AutomationHistoryStore() *automations.RunHistoryStore {
	return h.automationHistoryStore
}

func (c *HubController) Enqueue(id string, payload map[string]interface{}, connType string) error {

	bytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	return c.Ingest(id, bytes, connType)
}

// Ingest is the single entry for MQTT and HTTP messages. It only queues the
// message on the ordered ingress lane, so it never blocks the caller (paho's
// router goroutine for MQTT).
func (h *HubController) Ingest(id string, payload []byte, connType string) error {
	return h.ingress.Submit(ingressKey, func() { h.route(id, payload, connType) })
}

// IngestDeviceAvailability queues one zigbee2mqtt/<friendly_name>/availability frame on
// the ordered ingress lane. The friendly name must be non-empty; the payload is validated
// later on that device's lane. It never creates a device or enters the state-report path.
// It returns an error when the name is empty or the ingress lane rejects the work.
func (h *HubController) IngestDeviceAvailability(friendlyName string, payload []byte) error {
	if friendlyName == "" {
		return errors.New("availability friendly name is required")
	}
	if h == nil || h.ingress == nil {
		return errors.New("availability ingress is unavailable")
	}
	return h.ingress.Submit(ingressKey, func() { h.routeDeviceAvailability(friendlyName, payload) })
}

// routeDeviceAvailability runs on the ingress lane and hands one availability frame to
// the friendly-name device lane, the same lane key used by that device's state reports,
// so availability and state updates stay ordered.
func (h *HubController) routeDeviceAvailability(friendlyName string, payload []byte) {
	topic := friendlyName + "/availability"
	handler := newDeviceAvailabilityHandler(friendlyName, h.getDeviceProcessor())
	err := h.deviceLanes.Submit(deviceLaneKey(friendlyName), func() {
		if processErr := handler.ProcessPayload(topic, "mqtt", payload); processErr != nil {
			utils.LogErrorf("availability %s ignored: %v", topic, processErr)
		}
	})
	if err != nil {
		utils.LogErrorf("availability message %s not processed: %v", topic, err)
	}
}

// RegisterProviderDevice installs a discovered device on the same ordered lane
// used by its automations and later reports. The caller owns the device until
// this call and must not mutate its inventory after registration.
func (h *HubController) RegisterProviderDevice(ctx context.Context, device *devices.Device) error {
	if ctx == nil || device == nil || device.Provider == "" || device.GetFriendlyName() == "" {
		return errors.New("invalid provider device")
	}
	return h.deviceLanes.Do(ctx, device.GetFriendlyName(), func() error { return h.getDeviceProcessor().RegisterProviderDevice(device) })
}

// UpdateProviderDevice applies a confirmed report on its device lane. The map
// is copied before enqueueing; its values must be immutable scalar observations.
func (h *HubController) UpdateProviderDevice(ctx context.Context, id string, payload map[string]interface{}) error {
	if ctx == nil {
		return errors.New("context is required")
	}
	name, ok := h.getDeviceProcessor().DeviceName(id)
	if !ok {
		return errors.New("provider device not registered")
	}
	copy := maps.Clone(payload)
	return h.deviceLanes.Do(ctx, name, func() error { return h.getDeviceProcessor().UpdateProviderDevice(id, copy) })
}

// ProviderDeviceOffline serializes a provider disconnect with reports and marks
// the stored generation unavailable without discarding its last known values.
func (h *HubController) ProviderDeviceOffline(ctx context.Context, id string) error {
	if ctx == nil {
		return errors.New("context is required")
	}
	name, ok := h.getDeviceProcessor().DeviceName(id)
	if !ok {
		found, err := h.store.FindDeviceByIds([]string{id})
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return nil
		}
		device := found[0]
		if device == nil || device.Provider == "" {
			return errors.New("provider device not registered")
		}
		return h.deviceLanes.Do(ctx, device.GetFriendlyName(), func() error {
			device.SetAvailability(devices.OfflineAvailability)
			h.observeDeviceAlert(device, h.store.AppConfig().GetDeviceConfigCache())
			if err := h.store.StoreDevice(device.GetFriendlyName(), device); err != nil {
				return err
			}
			update := devices.NewUpdatePackage(id)
			update.Availability = devices.OfflineAvailability
			return h.eventHub.Broadcast(ws.DeviceUpdated, update)
		})
	}
	return h.deviceLanes.Do(ctx, name, func() error { return h.getDeviceProcessor().ProviderOffline(id) })
}

// RemoveProviderDevice retires one provider generation on its device lane and
// broadcasts a fresh list. Missing devices are safe during pre-discovery removal.
func (h *HubController) RemoveProviderDevice(ctx context.Context, id string) error {
	if ctx == nil {
		return errors.New("context is required")
	}
	if spatial.IsDerivedDeviceID(id) {
		return errors.New("derived presence devices follow their source mapping and cannot be removed directly")
	}
	found, err := h.store.FindDeviceByIds([]string{id})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return nil
	}
	device := found[0]
	if device == nil || device.Provider == "" {
		return errors.New("provider device not found")
	}
	if err := h.deviceLanes.Do(ctx, device.GetFriendlyName(), func() error { return h.getDeviceProcessor().RemoveDevice(id) }); err != nil {
		return err
	}
	h.forgetDeviceAlert(id)
	if engine := h.presenceEngine.Load(); engine != nil {
		engine.Remove(id)
	}
	all, err := h.store.AllDevices()
	if err != nil {
		return err
	}
	return h.eventHub.Broadcast(ws.DeviceList, all)
}

func (m *HubController) TriggerAutomation(device *devices.Device, payload map[string]interface{}) {
	m.automationEngine.HandleDevice(device, payload)
}

// TriggerManual runs a manual trigger on the automation's device lane, ordered
// with that device's messages. Engine errors are returned unchanged; if the
// lane is full, shut down, or does not start the trigger before ctx ends, the
// error wraps ErrLaneBusy and the trigger does not run.
func (m *HubController) TriggerManual(ctx context.Context, automationId string, triggerName string) error {
	key := automationId
	if device, err := m.registrar.LookupById(automationId); err == nil {
		key = device.GetFriendlyName()
	}

	err := m.deviceLanes.Do(ctx, key, func() error {
		return m.automationEngine.HandleManual(automationId, triggerName)
	})
	if errors.Is(err, lanes.ErrLaneFull) || errors.Is(err, lanes.ErrClosed) || errors.Is(err, lanes.ErrNotStarted) {
		return fmt.Errorf("%w: %w", automationmodels.ErrLaneBusy, err)
	}
	return err
}

// removeDevice is called from the bridge lane. Join the device's own lane before
// retiring it so in-flight state/automation callbacks finish ahead of deletion.
func (m *HubController) removeDevice(id string) error {
	if spatial.IsDerivedDeviceID(id) {
		return errors.New("derived presence devices follow their source mapping and cannot be removed directly")
	}
	processor := m.getDeviceProcessor()
	key := id
	if name, active := processor.DeviceName(id); active {
		key = name
	} else if device, err := m.registrar.LookupById(id); err == nil {
		key = device.GetFriendlyName()
	}
	remove := func() error {
		err := processor.RemoveDevice(id)
		if err == nil {
			m.forgetDeviceAlert(id)
			if engine := m.presenceEngine.Load(); engine != nil {
				engine.Remove(id)
			}
		}
		return err
	}
	if key == bridgeKey {
		return remove()
	} // Already on this lane; Do would wait on itself.
	ctx, cancel := context.WithTimeout(m.ctx, laneShutdownTimeout)
	defer cancel()
	return m.deviceLanes.Do(ctx, key, remove)
}

// route runs on the ingress lane, which owns responseHandlers, and hands the
// message to its device (or bridge) lane.
func (m *HubController) route(id string, payload []byte, connType string) {
	h := m.responseHandler(id)
	if h == nil {
		utils.LogErrorf("no handler for topic %s, message ignored", id)
		return
	}

	err := m.deviceLanes.Submit(deviceLaneKey(id), func() {
		if err := h.ProcessPayload(id, connType, payload); err != nil {
			utils.LogErrorf("Job: %s Error: %s", id, err.Error())
		}
	})
	if err != nil {
		utils.LogErrorf("message %s not processed: %v", id, err)
	}
}

// deviceLaneKey keeps bridge-prefixed topics on the shared bridge lane and every other
// message on its friendly-name lane. State and availability handlers use this same key
// so frames for one device stay ordered.
func deviceLaneKey(id string) string {
	if strings.HasPrefix(id, "bridge") {
		return bridgeKey
	}
	return id
}

// SpatialHistoryService exposes the read side of the recorder without initialising device
// processing as a side effect of reading history.
func (m *HubController) SpatialHistoryService() *spatialhistory.Service {
	if recorder := m.spatialRecorder.Load(); recorder != nil {
		return recorder.Service()
	}
	return nil
}

// PurgeSpatialHistory deletes stored position history before cutoff through the
// recorder, serialising with in-memory buffers. It returns spatialhistory.ErrUnavailable
// when no recorder is configured.
func (m *HubController) PurgeSpatialHistory(before time.Time) error {
	recorder := m.spatialRecorder.Load()
	if recorder == nil {
		return spatialhistory.ErrUnavailable
	}
	return recorder.PurgeBefore(before)
}

// HandleIntegrationSignalChange reconciles automation integration references after an
// integration instance is updated/removed or a provider definition changes. The service calls
// this outside its own lock; affected recipes become unready or recover readiness immediately.
func (h *HubController) HandleIntegrationSignalChange(instanceID string, removed bool) {
	if h == nil || h.automationEngine == nil {
		return
	}
	h.automationEngine.RevalidateIntegrationReferences(instanceID, removed)
}

// HandleIntegrationPublication enqueues one committed integration snapshot for per-instance
// FIFO automation evaluation. It returns immediately so provider workers never wait on
// automation actions; a full or closed lane is rejected and counted by the executor.
func (h *HubController) HandleIntegrationPublication(event automations.IntegrationPublication) {
	if h == nil || h.integrationLanes == nil || event.InstanceID == "" {
		return
	}
	if err := h.integrationLanes.Submit(event.InstanceID, func() {
		h.automationEngine.HandleIntegrationPublication(event)
	}); err != nil {
		utils.LogWarnf("integration automation publication rejected: %v", err)
	}
}

// LaneStats combines the ingress, device and integration automation executors for health
// reporting. Capacity is the larger per-lane bound across executors (an upper bound, not the
// capacity of every lane); busy, queued and rejected are summed.
func (m *HubController) LaneStats() lanes.Stats {
	ingress := m.ingress.Stats()
	devices := m.deviceLanes.Stats()
	integration := lanes.Stats{}
	if m.integrationLanes != nil {
		integration = m.integrationLanes.Stats()
	}
	capacity := ingress.Capacity
	if devices.Capacity > capacity {
		capacity = devices.Capacity
	}
	if integration.Capacity > capacity {
		capacity = integration.Capacity
	}
	return lanes.Stats{
		Busy:     ingress.Busy + devices.Busy + integration.Busy,
		Queued:   ingress.Queued + devices.Queued + integration.Queued,
		Capacity: capacity,
		Rejected: ingress.Rejected + devices.Rejected + integration.Rejected,
	}
}

func (m *HubController) shutdownLanes() {
	m.shutdownOnce.Do(func() {
		defer func() {
			if m.shutdownDone != nil {
				close(m.shutdownDone)
			}
		}()
		if recorder := m.spatialRecorder.Load(); recorder != nil {
			recorder.Close()
		}
		if engine := m.presenceEngine.Load(); engine != nil {
			engine.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), laneShutdownTimeout)
		defer cancel()
		// Ingress first: draining it may still hand messages to device lanes.
		if err := m.ingress.Shutdown(ctx); err != nil {
			utils.LogErrorf("ingress lane shutdown: %v", err)
		}
		if err := m.deviceLanes.Shutdown(ctx); err != nil {
			utils.LogErrorf("device lanes shutdown: %v", err)
		}
		if m.integrationLanes != nil {
			if err := m.integrationLanes.Shutdown(ctx); err != nil {
				utils.LogErrorf("integration automation lane shutdown: %v", err)
			}
		}
		// Device and integration lanes are drained: no new automation runs can arrive, so flush pending
		// history and release its database.
		if m.runHistory != nil {
			if err := m.runHistory.Close(); err != nil {
				utils.LogErrorf("automation run history close: %v", err)
			}
		}
	})
}

// Shutdown stops lane ingestion, waits for in-flight work to drain, flushes and closes
// persisted automation history, and joins the shutdown goroutine. It is idempotent and
// bounded by ctx once started.
func (m *HubController) Shutdown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	go m.shutdownLanes()
	if m.shutdownDone == nil {
		return nil
	}
	select {
	case <-m.shutdownDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *HubController) responseHandler(id string) handler {

	if _, ok := m.responseHandlers[id]; !ok {
		if strings.HasPrefix(id, "bridge") {
			switch id {

			case "bridge/response/device/rename":
				var h = newBridgeDeviceRenameResponseHandler(m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/response/device/remove":
				var h = newBridgeDeviceRemoveResponseHandler(m.removeDevice, m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/response/device/interview":
				var h = newBridgeDeviceInterviewResponseHandler(m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/response/permit_join":
				var h = newBridgePermitJoinResponseHandler(m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/info":
				var h = newBridgeInfoHandler(m.store.AppConfig(), m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/response/networkmap":
				var h = newBridgeNetworkMapResponseHandler(m.meshMap)
				m.responseHandlers[id] = h
			case "bridge/response/device/ota_update/check":
				var h = newBridgeFirmwareCheckResponseHandler(m.firmware)
				m.responseHandlers[id] = h
			case "bridge/response/device/ota_update/update":
				var h = newBridgeFirmwareUpdateResponseHandler(m.firmware)
				m.responseHandlers[id] = h
			case "bridge/response/device/ota_update/update/abort":
				var h = newBridgeFirmwareAbortResponseHandler(m.firmware)
				m.responseHandlers[id] = h
			case "bridge/devices":
				var h = newBridgeConfigurationHandler(m.registrar, m.automationEngine, m.eventHub)
				m.responseHandlers[id] = h
			case "bridge/logging":
				var h = newBridgeLoggingHandler(m.eventHub)
				m.responseHandlers[id] = h
			}
		} else {

			processor := m.getDeviceProcessor()
			var h = newDeviceHandler(processor)
			m.responseHandlers[id] = h
		}
	}

	return m.responseHandlers[id]
}

// observeDeviceAlert feeds one complete accepted device snapshot to the optional
// alert watcher without touching device state or blocking on delivery.
func (d *HubController) observeDeviceAlert(device *devices.Device, cache *settings.DeviceConfigCache) {
	if d == nil || d.deviceAlerts == nil || device == nil {
		return
	}
	observation := notify.DeviceObservation{
		ID:           device.Id,
		Name:         device.GetFriendlyName(),
		Availability: device.GetAvailability(),
	}
	if cache != nil {
		observation.Disabled = cache.IsDeviceDisabled(device.Id)
	}
	if percent, ok := device.BatteryPercent(); ok {
		value := percent
		observation.BatteryPercent = &value
	}
	d.deviceAlerts.Observe(observation)
}

// observeDeviceAlertByID resolves an existing device for an availability event.
// Missing devices are ignored; this never creates a device.
func (d *HubController) observeDeviceAlertByID(id string, cache *settings.DeviceConfigCache) {
	if d == nil || d.deviceAlerts == nil || id == "" {
		return
	}
	if device, err := d.registrar.LookupById(id); err == nil && device != nil {
		d.observeDeviceAlert(device, cache)
		return
	}
	if device, err := d.store.FindDeviceById(id); err == nil && device != nil {
		d.observeDeviceAlert(device, cache)
	}
}

func (d *HubController) forgetDeviceAlert(id string) {
	if d != nil && d.deviceAlerts != nil && id != "" {
		d.deviceAlerts.Forget(id)
	}
}

// TODO: can be refactored to use a factory. for now we will keep it simple
// will have to create some shared context for hub controller so i can add that thre as well with the others
func (d *HubController) createDeviceProcessor() *services.DeviceProcessor {

	var engine *spatial.Engine
	appconfig := d.store.AppConfig()
	cache := appconfig.GetDeviceConfigCache()
	events := devices.NewDeviceRequestEvents()
	events.WithAvailabilityTimeout(time.Duration(d.DeviceAvailabilityTimeoutOverrideInHours) * time.Hour)
	events.WithOnNewDevice(func(device *devices.Device) {
		reportDeviceOutputError(device.Id, d.handleDeviceAdded(device))
		d.observeDeviceAlert(device, cache)
		if engine != nil {
			// Register or refresh the derived presence device as soon as its source is known.
			engine.Sync(device.Id)
		}
	})

	events.WithOnDeviceUpdated(func(device *devices.Device, p *devices.UpdatePackage) {
		reportDeviceOutputError(device.Id, d.handleDeviceUpdated(device, p))
		d.observeDeviceAlert(device, cache)
	})
	events.OnSpatialTargets = func(frame *devices.SpatialFrame) {
		reportDeviceOutputError(frame.Id, d.eventHub.Broadcast(ws.SpatialTargets, frame))
		if engine != nil {
			engine.Observe(frame)
		}
		if recorder := d.spatialRecorder.Load(); recorder != nil {
			recorder.Observe(frame)
		}
	}
	events.WithOnDeviceAvailabilityChanged(func(p *devices.UpdatePackage) {
		d.handleDeviceAvailabilityChanged(p)
		if engine != nil {
			engine.Sync(p.Id)
		}
		d.observeDeviceAlertByID(p.Id, cache)
	})

	events.WithOnDeviceMeasurementsUpdated(func(device *devices.Device, p map[string]interface{}) {
		reportDeviceOutputError(device.Id, d.handleDeviceMeasurementsUpdated(device, p))
	})

	events.WithOnDeviceAutomationTriggered(func(device *devices.Device, payload map[string]interface{}) {
		d.automationEngine.HandleDevice(device, payload)
	})
	events.WithOnDeviceStateAccepted(func(device *devices.Device, delta map[string]interface{}) {
		d.observeDeviceAlert(device, cache)
	})

	processor := services.NewDeviceProcessorBuilder().
		WithContext(d.ctx).
		WithRegistrar(d.registrar).
		WithStore(d.store).
		WithEvents(events).
		WithAutomationQuerier(d.automationEngine).
		Build()
	engine = spatial.NewEngine(spatial.Deps{
		Context: d.ctx,
		Config:  presenceConfig{cache: cache},
		Source: func(id string) (*devices.Device, bool) {
			device, err := d.registrar.LookupById(id)
			if err != nil || device == nil {
				return nil, false
			}
			return device, true
		},
		Sink:  presenceSink{processor: processor, store: d.store, eventHub: d.eventHub, forget: d.forgetDeviceAlert},
		Clock: utils.NewRealClock(),
	})
	engine.Start()
	d.presenceEngine.Store(engine)
	// Reconcile derived devices for already stored devices after a restart, so an offline or
	// quiet source does not keep pre-restart values.
	if stored, err := d.store.AllDevices(); err == nil {
		for _, device := range stored {
			engine.Sync(device.Id)
		}
	}

	appconfig.RegisterDeviceConfigUpdateListener(func(cfg *settings.DeviceConfig) {
		processor.OnDeviceConfigUpdated(cfg)
		if cfg.Id == "" {
			// Re-observe stored devices so only devices whose effective disabled
			// state changed clear their alert episode; unrelated default edits do
			// not reset healthy episodes or pending alerts.
			if stored, err := d.store.AllDevices(); err == nil {
				for _, device := range stored {
					d.observeDeviceAlert(device, cache)
				}
			}
		} else {
			if cfg.Disabled {
				d.forgetDeviceAlert(cfg.Id)
			}
			// A saved mapping or zone change must reconcile its derived device immediately.
			engine.Sync(cfg.Id)
		}
	})

	return processor
}

// presenceSink routes derived presence reports through the normal device processor, so they
// reach automations, history and WebSocket clients exactly like provider reports.
type presenceSink struct {
	processor *services.DeviceProcessor
	store     store.AppStore
	eventHub  ws.EventHub
	forget    func(deviceID string)
}

func (s presenceSink) Register(device *devices.Device) error {
	return s.processor.RegisterProviderDevice(device)
}

func (s presenceSink) Update(id string, payload map[string]interface{}) error {
	return s.processor.UpdateProviderDevice(id, payload)
}

func (s presenceSink) Offline(id string) error { return s.processor.ProviderOffline(id) }

// Remove retires the derived device and broadcasts the new device list, so an open browser
// drops it instead of keeping stale presence rows after a mapping is cleared.
func (s presenceSink) Remove(id string) error {
	if err := s.processor.RemoveDevice(id); err != nil {
		return err
	}
	if s.forget != nil {
		s.forget(id)
	}
	all, err := s.store.AllDevices()
	if err != nil {
		return err
	}
	return s.eventHub.Broadcast(ws.DeviceList, all)
}

// presenceConfig adapts saved device settings for the presence engine. A disabled device is
// treated as unmapped, which retires its derived device instead of freezing stale values.
type presenceConfig struct{ cache *settings.DeviceConfigCache }

func (c presenceConfig) Mapped(id string) bool {
	if c.cache.IsDeviceDisabled(id) {
		return false
	}
	return services.HasCompleteSpatialMapping(c.cache.SpatialMappings(id))
}

func (c presenceConfig) Zones(id string) []settings.SpatialZone { return c.cache.SpatialZones(id) }

func (d *HubController) handleDeviceAdded(device *devices.Device) error {
	return d.broadcastAndStoreDevice(ws.DeviceAdded, device, device)
}

func (d *HubController) handleDeviceUpdated(device *devices.Device, payload *devices.UpdatePackage) error {
	return d.broadcastAndStoreDevice(ws.DeviceUpdated, payload, device)
}

// Keep both independent effects in their existing order, even if either fails.
func (d *HubController) broadcastAndStoreDevice(event string, payload any, device *devices.Device) error {
	broadcastErr := d.eventHub.Broadcast(event, payload)
	if broadcastErr != nil {
		broadcastErr = fmt.Errorf("broadcast %s: %w", event, broadcastErr)
	}
	storeErr := d.store.StoreDevice(device.GetFriendlyName(), device)
	if storeErr != nil {
		storeErr = fmt.Errorf("store device: %w", storeErr)
	}
	return errors.Join(broadcastErr, storeErr)
}

func reportDeviceOutputError(id string, err error) {
	if err != nil {
		utils.LogErrorf("device %s output failed: %v", id, err)
	}
}

func (d *HubController) handleDeviceAvailabilityChanged(p *devices.UpdatePackage) {
	if err := d.eventHub.Broadcast(ws.DeviceUpdated, p); err != nil {
		reportDeviceOutputError(p.Id, fmt.Errorf("broadcast availability: %w", err))
	}
	// Persist the availability transition through the normal store funnel so the
	// last-known snapshot (spec 102) records it; failures are reported, never
	// allowed to change device semantics.
	if device, err := d.store.FindDeviceById(p.Id); err == nil && device != nil {
		if storeErr := d.store.StoreDevice(device.GetFriendlyName(), device); storeErr != nil {
			reportDeviceOutputError(p.Id, fmt.Errorf("store availability change: %w", storeErr))
		}
	}
	// Availability changes do not always persist a device, so invalidate the cached hub-state
	// fragment explicitly. This is notification-only and does not change device semantics.
	store.NotifyDeviceStateChanged(d.store, p.Id)
}

func (d *HubController) handleDeviceMeasurementsUpdated(device *devices.Device, payload map[string]interface{}) error {

	utils.LogTracef("handleDeviceMeasurementsUpdated: deviceId=%s friendlyName=%s keys=%d", device.Id, device.GetFriendlyName(), len(payload))

	if err := d.store.StoreMetrics(device.GetFriendlyName(), payload); err != nil {
		return fmt.Errorf("store metrics: %w", err)
	}
	return nil
}

func convertToMap(payload []byte) (map[string]interface{}, error) {

	if len(payload) == 0 {
		return nil, ErrorEmptyPayload
	}

	deviceMap := make(map[string]interface{})
	err := json.Unmarshal(payload, &deviceMap)
	if err != nil {
		return nil, err
	}
	if deviceMap == nil {
		return nil, fmt.Errorf("expected device JSON object")
	}

	return deviceMap, nil
}
