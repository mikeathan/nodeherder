package ws

// This file registers the hub WebSocket protocol, dispatches browser actions and
// broadcasts authoritative updates. Correlated settings saves are acknowledged
// separately so a browser can distinguish submission from persistence.

import (
	"encoding/json"
	"net/http"
	"node-herder/models/hub"
	"node-herder/models/settings"
	"node-herder/utils"
	"strings"

	"github.com/google/uuid"
	"github.com/olahol/melody"
)

const (
	settingsRequestIDKey = "requestId"
	settingsDeviceIDKey  = "id"
	maxSettingsDeviceID  = 256

	// maxRequestIDLength bounds an echoed envelope correlation id. The transport field
	// is opaque; it is validated only so an oversized or control-character value cannot
	// be reflected into a reply frame.
	maxRequestIDLength = 128

	settingsSaveFailure     = "Device settings could not be saved. Previous settings remain active."
	invalidSettingsRequest  = "Invalid settings save request identifier."
	invalidSettingsDeviceID = "Invalid settings device identifier."
)

const (

	// requests
	LoadAutomations = "loadAutomations"
	LoadDevice      = "loadDevice"
	LoadDeviceList  = "loadDeviceList"

	SaveAutomation          = "saveAutomation"
	DeleteAutomation        = "deleteAutomation"
	DeleteAutomationTrigger = "deleteAutomationTrigger"
	// LoadAutomationHistory requests one automation's bounded run snapshot.
	LoadAutomationHistory = "loadAutomationHistory"
	// ClearAutomationHistory clears one automation's retained run history.
	ClearAutomationHistory = "clearAutomationHistory"
	// RetargetAutomation moves a missing-device recipe to a replacement host.
	RetargetAutomation = "retargetAutomation"
	DeviceSetValue     = "deviceSetValue"
	DeviceRename       = "deviceRename"
	DeviceRemove       = "deviceRemove"
	DeviceInterview    = "deviceInterview"

	BridgePermitJoin           = "bridgePermitJoin"
	SaveLoggerConfig           = "saveLoggerConfig"
	SaveHistoryConfig          = "saveHistoryConfig"
	SaveHubSettings            = "saveHubSettings"
	SaveAssistantConfig        = "saveAssistantConfig"
	SaveDeviceConfigOverride   = "saveDeviceConfigOverride"
	DeleteDeviceConfigOverride = "deleteDeviceConfigOverride"
	// Observation identity triage. Results reuse the correlated deviceConfigSaveResult
	// envelope rather than introducing a second acknowledgement channel.
	SaveObservationIdentity   = "saveObservationIdentity"
	DeleteObservationIdentity = "deleteObservationIdentity"
	// Observation range calibration uses the same correlated ack channel.
	SaveObservationCalibration  = "saveObservationCalibration"
	ResetObservationCalibration = "resetObservationCalibration"
	SaveDeviceConfigDefaults    = "saveDeviceConfigDefaults"
	SaveDashboardGroup          = "saveDashboardGroup"
	RenameDashboardGroup        = "renameDashboardGroup"
	DeleteDashboardGroup        = "deleteDashboardGroup"
	ImportDashboardGroups       = "importDashboardGroups"
	LoadDashboardGroups         = "loadDashboardGroups"
	LoadAppconfig               = "loadAppConfig"

	LoadMetrics = "loadMetrics"

	LoadMCPStatus    = "loadMCPStatus"
	LoadSystemHealth = "loadSystemHealth"
	RestartMCP       = "restartMCP"
	StopMCP          = "stopMCP"
	StartMCP         = "startMCP"

	// response
	Automations   = "automations"
	DeviceList    = "deviceList"
	Device        = "device"
	DeviceAdded   = "deviceAdded"
	DeviceUpdated = "deviceUpdated" // returns back updated properties of type DeviceUpdated
	// SpatialTargets carries a complete, synchronized snapshot of a device's mapped target
	// slots (devices.SpatialFrame). It is additive: consumers fall back to DeviceUpdated.
	SpatialTargets = "spatialTargets"
	// Observations carries a complete, bounded snapshot of wireless observation state. It is
	// additive and independent of device state.
	Observations     = "observations"
	OperationFailed  = "operationFailed"
	OperationSuccess = "operationSuccess"
	// DeviceConfigSaveResult carries correlated persistence results for opt-in settings saves.
	DeviceConfigSaveResult = "deviceConfigSaveResult"
	AutomationUpdated      = "automationUpdated" // returns back upated automation
	// AutomationHistory carries a bounded run snapshot for one automation.
	AutomationHistory = "automationHistory"
	// AutomationHistoryCleared broadcasts a clear-all result and new generations
	// so every open history view converges (spec 117).
	AutomationHistoryCleared = "automationHistoryCleared"
	// AutomationRun carries one new run record to open history views.
	AutomationRun = "automationRun"

	Metrics         = "metrics"
	AppConfig       = "appConfig"
	BridgeConfig    = "bridgeConfig"
	DashboardGroups = "dashboardGroups"
	MCPStatus       = "mcpStatus"
	// SystemHealth carries a read-only aggregate health snapshot. It is requested
	// with loadSystemHealth and pushed only when the operator-visible state changes.
	SystemHealth = "systemHealth"
	// ZigbeeNetworkMap carries the bounded mesh map request state and latest
	// validated snapshot. It is requested through HTTP and pushed on state changes.
	ZigbeeNetworkMap = "zigbeeNetworkMap"
)

type EventHub interface {
	Broadcast(eventName string, data interface{}) error
	// Diagnostics reports process-lifetime fan-out failures without logging or sending.
	Diagnostics() BroadcastDiagnostics
	Start()
	Close() error
	EmitBridgeConfig()
	EmitDeviceList(names []string)
	EmitDevice(name string) error
	OnLoadAutomations(action func() interface{})
	OnLoadDevices(action func() interface{})
	OnLoadDevice(action func(id string) (interface{}, error))
	OnLoadDeviceList(action func(ids []string) interface{})
	OnDeviceSetValue(func(payload interface{}) error)
	OnDeviceRename(func(payload interface{}) error)
	OnDeviceRemove(func(payload interface{}) error)
	OnDeviceInterview(func(payload interface{}) error)
	OnBridgePermitJoin(func(payload interface{}) error)
	OnSaveAutomation(func(payload interface{}) (interface{}, error))
	OnDeleteAutomation(func(payload interface{}) (interface{}, error))
	OnDeleteAutomationTrigger(func(payload interface{}) (interface{}, error))
	OnLoadAutomationHistory(func(payload interface{}) (interface{}, error))
	OnClearAutomationHistory(func(payload interface{}) (interface{}, error))
	OnRetargetAutomation(func(payload interface{}) (interface{}, error))
	OnLoadMetrics(action func(interface{}) (interface{}, error))
	OnLoadAppConfig(action func() (interface{}, error))
	OnLoadBridgeConfig(action func() (interface{}, error))
	OnSaveDeviceConfigOverride(func(payload interface{}) error)
	OnDeleteDeviceConfigOverride(func(payload interface{}) error)
	OnSaveObservationIdentity(func(payload interface{}) error)
	OnDeleteObservationIdentity(func(payload interface{}) error)
	OnSaveObservationCalibration(func(payload interface{}) error)
	OnResetObservationCalibration(func() error)
	OnSaveDeviceConfigDefaults(func(payload interface{}) error)
	OnSaveHistoryConfig(func(payload interface{}) error)
	// OnSaveHubSettings persists the timezone and MQTT base topic and returns the
	// updated public app config for the shared broadcast.
	OnSaveHubSettings(func(payload interface{}) (interface{}, error))
	OnSaveLoggerConfig(func(payload interface{}) error)
	OnSaveAssistantConfig(func(payload interface{}) error)
	OnSaveDashboardGroup(action func(payload interface{}) error)
	OnRenameDashboardGroup(action func(payload interface{}) (interface{}, error))
	OnImportDashboardGroups(action func(payload interface{}) error)
	OnLoadDashboardGroups(action func() (interface{}, error))
	OnDeleteDashboardGroup(action func(payload interface{}) error)
	OnLoadMCPStatus(action func() (interface{}, error))
	OnLoadSystemHealth(action func() (interface{}, error))
	OnRestartMCP(action func() (interface{}, error))
	OnStopMCP(action func() (interface{}, error))
	OnStartMCP(action func() (interface{}, error))
	HandleRequest(w http.ResponseWriter, r *http.Request) error
	Context() hub.Context
}

type eventHubImpl struct {
	server                        WebSocket
	onLoadAutomations             func() interface{}
	onLoadDevices                 func() interface{}
	onLoadDeviceList              (func([]string) interface{})
	onLoadDevice                  func(id string) (interface{}, error)
	onLoadMetrics                 func(interface{}) (interface{}, error)
	onSaveAutomation              func(interface{}) (interface{}, error)
	onDeviceSetValue              func(interface{}) error
	onDeviceRename                func(interface{}) error
	onDeviceRemove                func(interface{}) error
	onDeviceInterview             func(interface{}) error
	onBridgePermitJoin            func(interface{}) error
	onDeleteAutomation            func(interface{}) (interface{}, error)
	onDeleteAutomationTrigger     func(interface{}) (interface{}, error)
	onLoadAutomationHistory       func(interface{}) (interface{}, error)
	onClearAutomationHistory      func(interface{}) (interface{}, error)
	onRetargetAutomation          func(interface{}) (interface{}, error)
	onLoadAppConfig               func() (interface{}, error)
	onLoadBridgeConfig            func() (interface{}, error)
	onSaveDeviceConfigOverride    func(interface{}) error
	onDeleteDeviceConfigOverride  func(interface{}) error
	onSaveObservationIdentity     func(interface{}) error
	onDeleteObservationIdentity   func(interface{}) error
	onSaveObservationCalibration  func(interface{}) error
	onResetObservationCalibration func() error
	onSaveDeviceConfigDefaults    func(interface{}) error
	onSaveHistoryConfig           func(interface{}) error
	onSaveHubSettings             func(interface{}) (interface{}, error)
	onSaveLoggerConfig            func(interface{}) error
	onSaveAssistantConfig         func(interface{}) error
	onSaveDashboardGroup          func(interface{}) error
	onRenameDashboardGroup        func(interface{}) (interface{}, error)
	onDeleteDashboardGroup        func(payload interface{}) error
	onImportDashboardGroups       func(payload interface{}) error
	onLoadDashboardGroups         func() (interface{}, error)
	onLoadMCPStatus               func() (interface{}, error)
	onLoadSystemHealth            func() (interface{}, error)
	onRestartMCP                  func() (interface{}, error)
	onStopMCP                     func() (interface{}, error)
	onStartMCP                    func() (interface{}, error)
	requestContext                hub.Context
}

func NewWsHub() EventHub {
	return &eventHubImpl{
		server:                        NewWebSocket(),
		onSaveAutomation:              func(payload interface{}) (interface{}, error) { return nil, nil },
		onLoadMetrics:                 func(interface{}) (interface{}, error) { return nil, nil },
		onDeleteAutomation:            func(payload interface{}) (interface{}, error) { return nil, nil },
		onDeleteAutomationTrigger:     func(payload interface{}) (interface{}, error) { return nil, nil },
		onLoadAutomationHistory:       func(interface{}) (interface{}, error) { return nil, nil },
		onClearAutomationHistory:      func(interface{}) (interface{}, error) { return nil, nil },
		onRetargetAutomation:          func(interface{}) (interface{}, error) { return nil, nil },
		onDeviceSetValue:              func(payload interface{}) error { return nil },
		onDeviceRename:                func(payload interface{}) error { return nil },
		onDeviceRemove:                func(payload interface{}) error { return nil },
		onDeviceInterview:             func(payload interface{}) error { return nil },
		onBridgePermitJoin:            func(payload interface{}) error { return nil },
		onLoadDevice:                  func(id string) (interface{}, error) { return nil, nil },
		onLoadDeviceList:              func(ids []string) interface{} { return nil },
		onLoadDevices:                 func() interface{} { return nil },
		onLoadAutomations:             func() interface{} { return nil },
		onLoadAppConfig:               func() (interface{}, error) { return nil, nil },
		onLoadBridgeConfig:            func() (interface{}, error) { return nil, nil },
		onSaveDeviceConfigOverride:    func(payload interface{}) error { return nil },
		onDeleteDeviceConfigOverride:  func(payload interface{}) error { return nil },
		onSaveObservationIdentity:     func(payload interface{}) error { return nil },
		onDeleteObservationIdentity:   func(payload interface{}) error { return nil },
		onSaveObservationCalibration:  func(payload interface{}) error { return nil },
		onResetObservationCalibration: func() error { return nil },
		onSaveDeviceConfigDefaults:    func(payload interface{}) error { return nil },
		onSaveHistoryConfig:           func(payload interface{}) error { return nil },
		onSaveHubSettings:             func(payload interface{}) (interface{}, error) { return nil, nil },
		onSaveLoggerConfig:            func(payload interface{}) error { return nil },
		onSaveAssistantConfig:         func(payload interface{}) error { return nil },
		onSaveDashboardGroup:          func(payload interface{}) error { return nil },
		onDeleteDashboardGroup:        func(payload interface{}) error { return nil },
		onRenameDashboardGroup:        func(payload interface{}) (interface{}, error) { return nil, nil },
		onImportDashboardGroups:       func(payload interface{}) error { return nil },
		onLoadDashboardGroups:         func() (interface{}, error) { return nil, nil },
		onLoadMCPStatus:               func() (interface{}, error) { return nil, nil },
		onLoadSystemHealth:            func() (interface{}, error) { return nil, nil },
		onRestartMCP:                  func() (interface{}, error) { return nil, nil },
		onStopMCP:                     func() (interface{}, error) { return nil, nil },
		onStartMCP:                    func() (interface{}, error) { return nil, nil },
		requestContext:                NewRequestContext(),
	}
}

func (h *eventHubImpl) Context() hub.Context {
	return h.requestContext
}

func (h *eventHubImpl) HandleRequest(w http.ResponseWriter, r *http.Request) error {
	return h.server.HandleRequest(w, r)
}

func (h *eventHubImpl) OnDeviceSetValue(action func(p interface{}) error) {
	h.onDeviceSetValue = action
}

func (h *eventHubImpl) OnDeviceRename(action func(p interface{}) error) {
	h.onDeviceRename = action
}

func (h *eventHubImpl) OnDeviceRemove(action func(p interface{}) error) {
	h.onDeviceRemove = action
}

func (h *eventHubImpl) OnDeviceInterview(action func(p interface{}) error) {
	h.onDeviceInterview = action
}

func (h *eventHubImpl) OnBridgePermitJoin(action func(p interface{}) error) {
	h.onBridgePermitJoin = action
}

func (h *eventHubImpl) OnLoadAutomations(action func() interface{}) {
	h.onLoadAutomations = action
}

func (h *eventHubImpl) OnLoadDevice(action func(id string) (interface{}, error)) {
	h.onLoadDevice = action
}

func (h *eventHubImpl) OnLoadAppConfig(action func() (interface{}, error)) {
	h.onLoadAppConfig = action
}

func (h *eventHubImpl) OnLoadBridgeConfig(action func() (interface{}, error)) {
	h.onLoadBridgeConfig = action
}

func (h *eventHubImpl) OnSaveDeviceConfigOverride(action func(payload interface{}) error) {
	h.onSaveDeviceConfigOverride = action
}

func (h *eventHubImpl) OnDeleteDeviceConfigOverride(action func(payload interface{}) error) {
	h.onDeleteDeviceConfigOverride = action
}

// OnSaveObservationIdentity registers the handler that persists one triage decision.
func (h *eventHubImpl) OnSaveObservationIdentity(action func(payload interface{}) error) {
	h.onSaveObservationIdentity = action
}

// OnDeleteObservationIdentity registers the handler that reverts one triage decision.
func (h *eventHubImpl) OnDeleteObservationIdentity(action func(payload interface{}) error) {
	h.onDeleteObservationIdentity = action
}

// OnSaveObservationCalibration registers the handler that persists validated range calibration.
func (h *eventHubImpl) OnSaveObservationCalibration(action func(payload interface{}) error) {
	h.onSaveObservationCalibration = action
}

// OnResetObservationCalibration registers the handler that restores default range calibration.
func (h *eventHubImpl) OnResetObservationCalibration(action func() error) {
	h.onResetObservationCalibration = action
}

func (h *eventHubImpl) OnSaveDeviceConfigDefaults(action func(payload interface{}) error) {
	h.onSaveDeviceConfigDefaults = action
}

func (h *eventHubImpl) OnSaveHistoryConfig(action func(payload interface{}) error) {
	h.onSaveHistoryConfig = action
}

// OnSaveHubSettings registers the shared timezone/MQTT save handler.
func (h *eventHubImpl) OnSaveHubSettings(action func(payload interface{}) (interface{}, error)) {
	h.onSaveHubSettings = action
}

func (h *eventHubImpl) OnLoadMetrics(action func(p interface{}) (interface{}, error)) {
	h.onLoadMetrics = action
}

func (h *eventHubImpl) OnLoadDeviceList(action func(ids []string) interface{}) {
	h.onLoadDeviceList = action
}

func (h *eventHubImpl) OnLoadDevices(action func() interface{}) {
	h.onLoadDevices = action
}

func (h *eventHubImpl) OnSaveAutomation(action func(p interface{}) (interface{}, error)) {
	h.onSaveAutomation = action
}

func (h *eventHubImpl) OnDeleteAutomation(action func(p interface{}) (interface{}, error)) {
	h.onDeleteAutomation = action
}

func (h *eventHubImpl) OnDeleteAutomationTrigger(action func(p interface{}) (interface{}, error)) {
	h.onDeleteAutomationTrigger = action
}

// OnLoadAutomationHistory registers the bounded run-history snapshot handler.
func (h *eventHubImpl) OnLoadAutomationHistory(action func(p interface{}) (interface{}, error)) {
	h.onLoadAutomationHistory = action
}

// OnClearAutomationHistory registers the retained run-history clear handler.
// It returns the empty snapshot so every tab converges.
func (h *eventHubImpl) OnClearAutomationHistory(action func(p interface{}) (interface{}, error)) {
	h.onClearAutomationHistory = action
}

// OnRetargetAutomation registers the orphaned-recipe move handler.
func (h *eventHubImpl) OnRetargetAutomation(action func(p interface{}) (interface{}, error)) {
	h.onRetargetAutomation = action
}

func (h *eventHubImpl) OnSaveLoggerConfig(action func(payload interface{}) error) {
	h.onSaveLoggerConfig = action
}

func (h *eventHubImpl) OnSaveAssistantConfig(action func(payload interface{}) error) {
	h.onSaveAssistantConfig = action
}

func (h *eventHubImpl) OnSaveDashboardGroup(action func(payload interface{}) error) {
	h.onSaveDashboardGroup = action
}

func (h *eventHubImpl) OnRenameDashboardGroup(action func(payload interface{}) (interface{}, error)) {
	h.onRenameDashboardGroup = action
}

func (h *eventHubImpl) OnDeleteDashboardGroup(action func(payload interface{}) error) {
	h.onDeleteDashboardGroup = action
}

func (h *eventHubImpl) OnImportDashboardGroups(action func(payload interface{}) error) {
	h.onImportDashboardGroups = action
}

func (h *eventHubImpl) OnLoadDashboardGroups(action func() (interface{}, error)) {
	h.onLoadDashboardGroups = action
}

func (h *eventHubImpl) OnLoadMCPStatus(action func() (interface{}, error)) {
	h.onLoadMCPStatus = action
}

func (h *eventHubImpl) OnLoadSystemHealth(action func() (interface{}, error)) {
	h.onLoadSystemHealth = action
}

func (h *eventHubImpl) OnRestartMCP(action func() (interface{}, error)) {
	h.onRestartMCP = action
}

func (h *eventHubImpl) OnStopMCP(action func() (interface{}, error)) {
	h.onStopMCP = action
}

func (h *eventHubImpl) OnStartMCP(action func() (interface{}, error)) {
	h.onStartMCP = action
}

func (h *eventHubImpl) EmitDevice(name string) error {
	msg, err := h.onLoadDevice(name)
	if err != nil {
		return err
	}
	return h.Broadcast(Device, msg)
}

func (h *eventHubImpl) EmitBridgeConfig() {
	cfg, err := h.onLoadBridgeConfig()
	if err != nil {
		utils.LogErrorf("Failed to load bridge config: %v", err)
		return
	}

	h.Broadcast(BridgeConfig, cfg)
}

func (h *eventHubImpl) EmitDeviceList(ids []string) {
	msg := h.onLoadDeviceList(ids)

	h.Broadcast(DeviceList, msg)
}

func (h *eventHubImpl) Broadcast(eventName string, data interface{}) error {
	return h.server.Broadcast(eventName, data)
}

func (h *eventHubImpl) Diagnostics() BroadcastDiagnostics {
	return h.server.Diagnostics()
}

func (h *eventHubImpl) Close() error {
	return h.server.Close()
}

func (h *eventHubImpl) Start() {
	h.server.Start(func(session *melody.Session, message []byte) {
		h.handleHubEvents(wsRequest{session: session}, message)
	})
}

// wsRequest carries the per-frame correlation context. Handlers run concurrently on
// each session's read pump, so this must never live on eventHubImpl.
type wsRequest struct {
	session   *melody.Session
	requestID string
}

// TODO: abstract this so we can mock it
func (c *eventHubImpl) handleHubEvents(request wsRequest, message []byte) {
	var eventMsg = &EventMessage{}

	if err := json.Unmarshal(message, &eventMsg); err != nil {
		// Melody invokes this from a session callback; a remote frame here would add
		// another broadcast for every malformed message.
		utils.LogLocalWarnf("wsServer handleHubEvents: unmarshal error: %s", err.Error())
		return
	}
	// An invalid correlation id is ignored rather than reflected; the request keeps the
	// legacy broadcast behaviour.
	if validRequestID(eventMsg.ID) {
		request.requestID = eventMsg.ID
	}

	switch eventMsg.Type {

	case LoadAutomations:
		msg := c.onLoadAutomations()
		if err := c.respond(request, Automations, msg, false); err != nil {
			utils.LogLocalErrorf("Failed to respond with automations %s", err.Error())
		}

	case LoadMetrics:
		// Correlation makes silence indistinguishable from a dropped reply, so handler
		// errors must answer the requester instead of leaving the chart waiting.
		c.execute(request, eventExecutorOptionsWithResult(eventMsg.Payload, wrapPayloadWithResult(c.onLoadMetrics), Metrics))

	case LoadAppconfig:
		c.execute(request, eventExecutorOptionsWithResult(nil, wrapNoPayload(c.onLoadAppConfig), AppConfig))

	case SaveDeviceConfigOverride:
		c.saveDeviceConfigOverride(request, eventMsg.Payload)

	case DeleteDeviceConfigOverride:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeleteDeviceConfigOverride)))

	case SaveObservationIdentity:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveObservationIdentity)))

	case DeleteObservationIdentity:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeleteObservationIdentity)))

	case SaveObservationCalibration:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveObservationCalibration)))

	case ResetObservationCalibration:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(func(interface{}) error {
			return c.onResetObservationCalibration()
		})))

	case SaveDeviceConfigDefaults:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveDeviceConfigDefaults)))

	case SaveHistoryConfig:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveHistoryConfig)))

	case SaveHubSettings:
		// Shared hub settings converge every tab, so the updated app config is
		// broadcast even when the request is correlated.
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onSaveHubSettings), AppConfig))

	case SaveAutomation:
		// A save can change publication status; broadcast the inventory to every tab.
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onSaveAutomation), Automations))

	case LoadAutomationHistory:
		c.execute(request, eventExecutorOptionsWithResult(eventMsg.Payload, wrapPayloadWithResult(c.onLoadAutomationHistory), AutomationHistory))

	case ClearAutomationHistory:
		// Clear returns the empty snapshot so every open history view converges.
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onClearAutomationHistory), AutomationHistory))

	case RetargetAutomation:
		// A move changes the inventory for every tab; broadcast the full list.
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onRetargetAutomation), Automations))

	case DeleteAutomation:
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onDeleteAutomation), Automations))

	case DeleteAutomationTrigger:
		c.execute(request, eventExecutorOptionsWithBroadcastResult(eventMsg.Payload, wrapPayloadWithResult(c.onDeleteAutomationTrigger), AutomationUpdated))

	case DeviceSetValue:
		c.execute(request, eventExecutorOptionsWithoutSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeviceSetValue)))

	case DeviceRename:
		c.execute(request, eventExecutorOptionsWithoutSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeviceRename)))

	case DeviceRemove:
		c.execute(request, eventExecutorOptionsWithoutSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeviceRemove)))

	case DeviceInterview:
		c.execute(request, eventExecutorOptionsWithoutSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeviceInterview)))

	case BridgePermitJoin:
		c.execute(request, eventExecutorOptionsWithoutSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onBridgePermitJoin)))

	case SaveLoggerConfig:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveLoggerConfig)))

	case SaveAssistantConfig:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveAssistantConfig)))

	case SaveDashboardGroup:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onSaveDashboardGroup)))

	case RenameDashboardGroup:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadWithResult(c.onRenameDashboardGroup)))

	case DeleteDashboardGroup:
		c.execute(request, eventExecutorOptionsWithSuccess(eventMsg.Payload, wrapPayloadNoResult(c.onDeleteDashboardGroup)))

	case ImportDashboardGroups:
		// will need refactoring
		err := c.onImportDashboardGroups(eventMsg.Payload)
		if err != nil {
			utils.LogLocalErrorf("Failed to import dashboard groups: %v", err)
			if replyErr := c.respondFailure(request, err.Error()); replyErr != nil {
				utils.LogLocalErrorf("Failed to report dashboard import failure: %v", replyErr)
			}
			return
		}
		res, err := c.onLoadDashboardGroups()
		if err != nil {
			utils.LogLocalErrorf("Failed to load dashboard groups: %v", err)
			if replyErr := c.respondFailure(request, err.Error()); replyErr != nil {
				utils.LogLocalErrorf("Failed to report dashboard import failure: %v", replyErr)
			}
			return
		}
		ds, ok := res.(map[string]*settings.DashboardGroup)
		if !ok {
			utils.LogLocalErrorf("onLoadDashboardGroups: Failed to cast to map[string]*settings.DashboardGroup")
			if replyErr := c.respondFailure(request, "Failed to cast to map[string]*settings.DashboardGroup"); replyErr != nil {
				utils.LogLocalErrorf("Failed to report dashboard import failure: %v", replyErr)
			}
			return
		}

		// The imported groups are shared state: every tab must converge, so this stays
		// a broadcast even for a correlated request.
		if err := c.respond(request, DashboardGroups, ds, true); err != nil {
			utils.LogLocalErrorf("Failed to broadcast onLoadDashboardGroups %s", err.Error())
			if replyErr := c.respondFailure(request, err.Error()); replyErr != nil {
				utils.LogLocalErrorf("Failed to report dashboard import failure: %v", replyErr)
			}
		}

	case LoadDashboardGroups:
		c.execute(request, eventExecutorOptionsWithResult(nil, wrapNoPayload(c.onLoadDashboardGroups), DashboardGroups))

	case LoadMCPStatus:
		c.execute(request, eventExecutorOptionsWithResult(nil, wrapNoPayload(c.onLoadMCPStatus), MCPStatus))

	case LoadSystemHealth:
		c.execute(request, eventExecutorOptionsWithResult(nil, wrapNoPayload(c.onLoadSystemHealth), SystemHealth))

	case RestartMCP:
		c.execute(request, eventExecutorOptionsWithBroadcastResult(nil, wrapNoPayload(c.onRestartMCP), MCPStatus))

	case StopMCP:
		c.execute(request, eventExecutorOptionsWithBroadcastResult(nil, wrapNoPayload(c.onStopMCP), MCPStatus))

	case StartMCP:
		c.execute(request, eventExecutorOptionsWithBroadcastResult(nil, wrapNoPayload(c.onStartMCP), MCPStatus))

	default:

		utils.LogLocalWarnf("Unknown event type: %s", eventMsg.Type)
		return
	}
}

func (c *eventHubImpl) execute(request wsRequest, opts *eventExecutorOptions) {

	if opts.Action == nil {
		return
	}

	// TODO:
	//if we expect payload and is empty the
	// if payload == nil {
	// 	c.Broadcast(OperationFailed, "payload is empty")
	// 	return
	// }

	result, err := opts.Action(opts.Payload)
	if err != nil {
		if opts.ReportError {
			if replyErr := c.respondFailure(request, err.Error()); replyErr != nil {
				utils.LogLocalErrorf("Failed to report OperationFailed %s", replyErr.Error())
			}
		}
		return
	}

	if !opts.ReportSuccess {
		return
	}

	var reportResult any = nil
	if opts.ReportResult {
		reportResult = result
	}

	var successEvent = opts.SuccessEvent
	if successEvent == "" {
		successEvent = OperationSuccess
	}
	err = c.respond(request, successEvent, reportResult, opts.BroadcastResult)
	if err != nil {
		utils.LogLocalErrorf("Failed to send successEvent %s. Error: %s", successEvent, err.Error())
		// A rejected result must still answer the request, otherwise the browser waits with
		// no diagnostic until its timeout fires.
		if replyErr := c.respondFailure(request, err.Error()); replyErr != nil {
			utils.LogLocalErrorf("Failed to report OperationFailed %s", replyErr.Error())
		}
	}
}

// respond writes a successful result. A correlated per-request result goes only to the
// requesting session; shared state (BroadcastResult) and uncorrelated requests keep the
// legacy fan-out so other tabs stay in sync and older clients keep working.
func (c *eventHubImpl) respond(request wsRequest, eventName string, data interface{}, broadcastResult bool) error {
	if request.session == nil || request.requestID == "" || broadcastResult {
		return c.server.Broadcast(eventName, data)
	}
	return c.server.Reply(request.session, eventName, data, request.requestID)
}

// respondFailure reports an error to the requester when the frame was correlated, and
// broadcasts it otherwise. Failures are never silent: if a targeted reply cannot be
// written, the caller logs it locally.
func (c *eventHubImpl) respondFailure(request wsRequest, message string) error {
	if request.session == nil || request.requestID == "" {
		return c.server.Broadcast(OperationFailed, message)
	}
	return c.server.Reply(request.session, OperationFailed, message, request.requestID)
}

// validRequestID accepts a bounded printable correlation token. The value is opaque and
// never authorises the request; validation only stops it being reflected oversized or
// with control characters.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}
	for index := 0; index < len(id); index++ {
		if id[index] < 0x20 || id[index] == 0x7f {
			return false
		}
	}
	return true
}

// validSettingsRequestID accepts a canonical UUID correlation token. Tokens
// identify one pending browser request; they never authorize the underlying save.
func validSettingsRequestID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

type deviceConfigSaveResult struct {
	RequestID string `json:"requestId"`
	DeviceID  string `json:"deviceId"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
}

func (c *eventHubImpl) saveDeviceConfigOverride(request wsRequest, payload interface{}) {
	fields, _ := payload.(map[string]interface{})
	token, correlated := fields[settingsRequestIDKey]
	if !correlated {
		c.execute(request, eventExecutorOptionsWithSuccess(payload, wrapPayloadNoResult(c.onSaveDeviceConfigOverride)))
		return
	}
	requestID, ok := token.(string)
	if !ok || !validSettingsRequestID(requestID) {
		if err := c.respondFailure(request, invalidSettingsRequest); err != nil {
			utils.LogLocalErrorf("Failed to report invalid settings request: %v", err)
		}
		return
	}
	deviceID, _ := fields[settingsDeviceIDKey].(string)
	if len(deviceID) > maxSettingsDeviceID || strings.TrimSpace(deviceID) == "" || strings.ContainsRune(deviceID, '\x00') {
		if err := c.respondFailure(request, invalidSettingsDeviceID); err != nil {
			utils.LogLocalErrorf("Failed to report invalid settings device: %v", err)
		}
		return
	}
	result := deviceConfigSaveResult{RequestID: requestID, DeviceID: deviceID}
	// Transport correlation metadata must not become part of the configuration callback.
	config := make(map[string]interface{}, len(fields)-1)
	for key, value := range fields {
		if key != settingsRequestIDKey {
			config[key] = value
		}
	}
	if c.onSaveDeviceConfigOverride == nil {
		result.Error = settingsSaveFailure
	} else if err := c.onSaveDeviceConfigOverride(config); err != nil {
		// Return bounded recovery guidance, not repository paths or storage internals.
		result.Error = settingsSaveFailure
	} else {
		result.Success = true
	}
	// The result belongs to the save subscriber on the requesting tab only; the payload
	// still carries requestId for its own acknowledgement path.
	if err := c.respond(request, DeviceConfigSaveResult, result, false); err != nil {
		utils.LogLocalErrorf("Failed to report settings save result: %v", err)
	}
}

// Event Executors
type eventAction func(payload interface{}) (interface{}, error)
type eventExecutorOptions struct {
	Payload       interface{}
	Action        eventAction
	SuccessEvent  string
	ReportResult  bool
	ReportSuccess bool
	ReportError   bool
	// BroadcastResult marks a result other sessions consume as shared state. A
	// correlated request still receives it through the broadcast, preserving the
	// cross-tab convergence that existed before correlation.
	BroadcastResult bool
}

func eventExecutorOptionsWithSuccess(payload interface{}, event eventAction) *eventExecutorOptions {
	return &eventExecutorOptions{
		Action:        event,
		Payload:       payload,
		SuccessEvent:  OperationSuccess,
		ReportResult:  false,
		ReportSuccess: true,
		ReportError:   true,
	}
}
func eventExecutorOptionsWithResult(payload interface{}, event eventAction, successEvent string) *eventExecutorOptions {
	return &eventExecutorOptions{
		Action:        event,
		Payload:       payload,
		SuccessEvent:  successEvent,
		ReportResult:  true,
		ReportSuccess: true,
		ReportError:   true,
	}
}

// eventExecutorOptionsWithBroadcastResult is for mutations whose result is a shared
// state snapshot (automation lists, dashboard groups, MCP status). Failures stay
// correlated; the successful snapshot is broadcast.
func eventExecutorOptionsWithBroadcastResult(payload interface{}, event eventAction, successEvent string) *eventExecutorOptions {
	opts := eventExecutorOptionsWithResult(payload, event, successEvent)
	opts.BroadcastResult = true
	return opts
}

func eventExecutorOptionsWithoutSuccess(payload interface{}, event eventAction) *eventExecutorOptions {
	return &eventExecutorOptions{
		Action:        event,
		Payload:       payload,
		ReportResult:  false,
		ReportSuccess: false,
		ReportError:   true,
	}
}

func wrapNoPayload(action func() (interface{}, error)) eventAction {
	return func(_ interface{}) (interface{}, error) {
		return action()
	}
}

func wrapPayloadWithResult(action func(interface{}) (interface{}, error)) eventAction {
	return func(payload interface{}) (interface{}, error) {
		return action(payload)
	}
}

func wrapPayloadNoResult(action func(interface{}) error) eventAction {
	return func(payload interface{}) (interface{}, error) {
		return nil, action(payload)
	}
}
