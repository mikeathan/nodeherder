package controllers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"node-herder/internal/automations"
	"node-herder/internal/controllers"
	mcpserver "node-herder/internal/mcp/server"
	metrics "node-herder/internal/metrics/domain"
	metricsquery "node-herder/internal/metrics/query"
	metricsservice "node-herder/internal/metrics/services"
	"node-herder/internal/notify"
	"node-herder/internal/services"
	"node-herder/internal/spatial"
	"node-herder/internal/ws"
	"node-herder/mocks"
	automationmodels "node-herder/models/automations"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/hub"
	"node-herder/models/logging"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/store"
	utils_test "node-herder/testing"
	"node-herder/testing/hubharness"
	"node-herder/utils"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	berrors "go.etcd.io/bbolt/errors"
)

const device1BatterySource = `{"id":"device 1","conn":"mqtt","power_source":"battery","humidity":92.49999999999999,"temperature":19.000000000000004,"availability":"online","last_seen":"2023-07-20T19:48:35+01:00","linkquality":47,"battery":98}`
const device2 = `{"battery":98, "humidity":71.2,  "linkquality":36.1,"temperature":17.1,"voltage":2999}`
const device3NoLastSeen = `{"id":"device 1","conn":"mqtt","power_source":"battery","humidity":91.12,"temperature":19.000000000000004,"availability":"online","linkquality":47,"battery":67}`

func TestProviderDeviceUsesOrderedHubPipeline(t *testing.T) {
	h := hubharness.NewFromBridge(t, []byte(`[]`), 0)
	device := devices.NewDevice("provider-device-id")
	device.FriendlyName = "Provider device"
	device.Provider = "esphome"
	device.ConnectionType = "esphome"
	entity := devices.NewEntity("temperature")
	entity.Type = bridge.NumericDataType
	entity.AccessMode = bridge.ReadAccessMode
	device.Exposes[entity.Name] = entity
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, h.Hub.RegisterProviderDevice(ctx, device))
	require.NoError(t, h.Hub.UpdateProviderDevice(ctx, device.Id, map[string]interface{}{"temperature": float64(21)}))
	stored, err := h.Store.FindDeviceById(device.Id)
	require.NoError(t, err)
	require.Equal(t, float64(21), stored.Exposes["temperature"].Data.Value())
	require.NoError(t, h.Hub.ProviderDeviceOffline(ctx, device.Id))
	stored, err = h.Store.FindDeviceById(device.Id)
	require.NoError(t, err)
	require.Equal(t, devices.OfflineAvailability, stored.GetAvailability())
}

func TestDoorTriggersDoorAlarmAutomation(t *testing.T) {
	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	deviceAutomation := utils_test.CreateDoorContactDurationWithAlarmTriggerAutomation("x01111111", "x02222222", mqtt)

	automationStorage := mocks.NewMockAutomationStorage[automations.Automation]([]automations.Automation{deviceAutomation})

	// setup device
	alarmDevice := utils_test.CreateAlarmDeviceWithDuration("x02222222", "alarm device", false, 1)
	doorSensorDevice := utils_test.CreateDoorSensorDevice("x01111111", "front door sensor", false)

	// setup bridgeInfo List
	devices := []*devices.Device{doorSensorDevice, alarmDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices)

	// register hub
	store := utils_test.CreateStore()
	hub := controllers.RegisterHubController(ws, store, mqtt)

	hub.WithAutomationStorage(automationStorage)

	//  publish deviceBridgeList to configure hub with devices
	mqtt.Publish("bridge/devices", deviceBridgeList)

	time.Sleep(100 * time.Millisecond)

	testCases := []struct {
		name           string
		value          bool
		expectedResult bool
	}{
		{"contact", true, true},
		{"contact", false, false},
		{"contact", true, true},
	}

	for _, testCase := range testCases {

		expose := testCase.name
		value := testCase.value
		expectedResult := testCase.expectedResult
		payload := map[string]any{expose: value}
		mqtt.Publish(doorSensorDevice.FriendlyName, payload)
		time.Sleep(100 * time.Millisecond) // Increased to account for mock delay

		alarm, _ := store.FindDeviceById("x02222222")
		if alarm.Exposes["alarm"].Data.Value() != expectedResult {
			t.Errorf("alarm should be %v when door sensor triggers", expectedResult)
		}
		if alarm.Exposes["duration"].Data.Value() != float64(2) {
			t.Errorf("alarm duration should be 2 got %v", alarm.Exposes["duration"].Data.Value())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestManualTriggerTurnsOnLightAutomation(t *testing.T) {

	wsServer := &mocks.NopWsServer{}
	mqtt := &mocks.MockMqttClient{}

	eventHub := &mocks.MockEventHub{}

	id := "Light attic"
	name := "light device"

	// create mqtt response for device with specified data
	// to simulate loop feedback
	mqtt.AddResponse(name, map[string]any{"state": "ON"})

	entity := utils_test.CreateEntity("state", bridge.BinaryDataType, "OFF")
	device := utils_test.CreateDeviceWithExposes(id, name, []*devices.Entity{entity})
	deviceBridgeList := utils_test.CreateBridgeInfoList([]*devices.Device{device})

	store := utils_test.CreateStore()
	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(deviceBridgeList)
	toggleLightTrigger := utils_test.CreateTriggerToggleLight(id, registrar, mqtt)

	// create device trigger automation without condition
	lightAutomation := automations.NewDevice(id)
	lightAutomation.Enabled = true
	lightAutomation.Triggers = append(lightAutomation.Triggers, toggleLightTrigger)

	automationStorage := mocks.NewMockAutomationStorage[automations.Automation]([]automations.Automation{lightAutomation})

	hub := controllers.RegisterHubController(wsServer, store, mqtt)
	hub.WithAutomationStorage(automationStorage)

	//  publish deviceBridgeList to configure hub with devices
	mqtt.Publish("bridge/devices", deviceBridgeList)

	time.Sleep(100 * time.Millisecond)

	//problem we dont call the hanlder as we dont send mqtt events

	hub.TriggerManual(context.Background(), id, "state")
	timeout := time.After(3 * time.Second)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			t.Fatal("timeout waiting for device state to change to ON")
		case <-ticker.C:
			device, _ := store.FindDeviceById(id)
			if device.Exposes["state"].Data.Value() == "ON" {
				return
			} else {
				t.Errorf("device state should be ON")
			}
		}
	}
}

func TestProcessorTriggerScheduledAutomation(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	deviceAutomation := utils_test.CreateDoorContactDurationWithAlarmTriggerAutomation("x01111111", "x02222222", mqtt)

	clock := mocks.NewMockClock(func() time.Time {
		return time.Now().UTC()
	})

	loc, _ := time.LoadLocation("Europe/London")
	now := time.Now().In(loc)
	start := now.Add(1000 * time.Millisecond)
	end := now.Add(3000 * time.Millisecond)

	deviceAutomation.Schedules = utils_test.CreateTimeSchedules(start, end)
	automationStorage := mocks.NewMockAutomationStorage[automations.Automation]([]automations.Automation{deviceAutomation})

	// setup device
	alarmDevice := utils_test.CreateAlarmDeviceWithDuration("x02222222", "alarm device", false, 2)
	doorSensorDevice := utils_test.CreateDoorSensorDevice("x01111111", "front door sensor", false)
	// setup bridgeInfo List
	devices := []*devices.Device{doorSensorDevice, alarmDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices)

	// register hub
	store := utils_test.CreateStore()

	// overide automation handlers
	wg := sync.WaitGroup{}

	automationHandlers := []automations.AutomationHandler{
		automations.NewAutomationScheduler(
			automations.WithContext(context.Background()),
			automations.WithSchedulerClock(clock),
			automations.WithCustomScheduleFuncs(map[string]func(automations.Automation) error{
				"enable": func(a automations.Automation) error {
					a.SetEnabled(true)
					wg.Done()
					return nil
				},
				"disable": func(a automations.Automation) error {
					a.SetEnabled(false)
					wg.Done()
					return nil
				},
			})),
	}

	wg.Add(2)

	hub := controllers.RegisterHubController(ws, store, mqtt, controllers.WithAutomationHandlers(automationHandlers))

	hub.WithAutomationStorage(automationStorage) // overide storage

	//  publish deviceBridgeList to configure hub with devices
	mqtt.Publish("bridge/devices", deviceBridgeList)

	time.Sleep(100 * time.Millisecond)

	testCases := []struct {
		name                 string
		value                bool
		expectedResult       bool
		sleepBeforeNextEvent time.Duration
	}{
		{"contact", true, true, 1000 * time.Millisecond},
		{"contact", false, false, 500 * time.Millisecond},
		{"contact", true, false, 1500 * time.Millisecond}, // this should not trigger automation chain as it should be disabled by schedule
	}

	for idx, testCase := range testCases {

		expose := testCase.name
		value := testCase.value
		expectedResult := testCase.expectedResult

		clock.Advance(testCase.sleepBeforeNextEvent)

		payload := map[string]any{expose: value}

		mqtt.Publish(doorSensorDevice.FriendlyName, payload)
		time.Sleep(100 * time.Millisecond)

		// alarm should be triggered only when schedule is due
		alarm, _ := store.FindDeviceById("x02222222")
		if alarm.Exposes["alarm"].Data.Value() != expectedResult {
			t.Errorf("case %d: alarm should be %v when door sensor triggers. got %v", idx, expectedResult, alarm.Exposes["alarm"].Data.Value())
		}
	}

	wg.Wait()
}

func TestProcessorTriggersStepActionDialAutomations(t *testing.T) {

	wg := &sync.WaitGroup{}
	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// SETUP START
	// setup automations
	dialRotateSlowTrigger := utils_test.CreateDialTriggerStepActionBrightness("x02222222", "x01111111", "dial_rotate_left_slow", mqtt)
	btn1PressTrigger := utils_test.CreateDialTriggerActionsBrightness("x02222222", "button_1_press", mqtt)
	btn2PressTrigger := utils_test.CreateDialTriggerActionsBrightness("x02222222", "button_2_press", mqtt)

	deviceAutomation := automations.NewDevice("human sensor")
	deviceAutomation.Id = "x01111111"
	deviceAutomation.FriendlyName = "dial button"
	deviceAutomation.Enabled = true
	deviceAutomation.Triggers = automations.TriggerList{dialRotateSlowTrigger, btn1PressTrigger, btn2PressTrigger}
	automationStorage := mocks.NewMockAutomationStorage[automations.Automation]([]automations.Automation{deviceAutomation})

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store := utils_test.CreateStore()

	// Dial devices fire rapid action events that feed automations — they must not
	// be throttled by the default 60s measurement debounce.
	dialCfg := settings.NewDeviceConfig("x01111111")
	dialCfg.DebounceOverrides["action"] = utils.IntervalFromMilliseconds(0)
	dialCfg.DebounceOverrides["action_time"] = utils.IntervalFromMilliseconds(0)
	store.AppConfig().SetDeviceConfigOverrides(dialCfg)

	// Light device receives rapid brightness updates from the dial automation
	lightCfg := settings.NewDeviceConfig("x02222222")
	lightCfg.DebounceOverrides["brightness"] = utils.IntervalFromMilliseconds(0)
	lightCfg.DebounceOverrides["color_temp"] = utils.IntervalFromMilliseconds(0)
	store.AppConfig().SetDeviceConfigOverrides(lightCfg)

	hub := controllers.RegisterHubController(ws, store, mqtt)
	hub.WithAutomationStorage(automationStorage) // overide storage
	//  publish deviceBridgeList to configure hub with devices
	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	// publish light device
	payload := map[string]any{"brightness": 10.0, "color_temp": 100}
	mqtt.Publish(lightDevice.FriendlyName, payload)

	// publish dial button device
	payload = map[string]any{"action": "button_2_hold"} // this event shouldnt trigger autonation as is not in automation condition
	mqtt.Publish(dialDevice.FriendlyName, payload)

	time.Sleep(100 * time.Millisecond)

	light, _ := store.FindDeviceById("x02222222")
	max := light.Exposes["brightness"].Attributes["max"].(float64)

	numTriggers := 10

	rotateStepAction := dialRotateSlowTrigger.Actions[0].(*automations.MqttStepAction)

	wg.Add(numTriggers)
	for i := 0; i < numTriggers; i++ {

		prevValue := light.Exposes["brightness"].Data.Value().(float64)

		action_time := 10 + (i * 2)
		payload = map[string]any{"action": "dial_rotate_left_slow", "action_direction": "left", "action_time": action_time, "action_type": "step"}
		mqtt.Publish(dialDevice.FriendlyName, payload)

		time.Sleep(100 * time.Millisecond)

		// assert. calculate expected value
		wantvalue := prevValue + (float64(action_time) * rotateStepAction.Data.(float64))
		gotValue := light.Exposes["brightness"].Data.Value().(float64)

		wantvalue = math.Min(wantvalue, max)

		if gotValue != wantvalue {
			t.Fatalf("brightness value mismatch. want %v got %v", wantvalue, gotValue)
		}

		wg.Done()
	}

	wg.Wait()
}

func TestHubEnableRemoteLogger(t *testing.T) {
	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// cleanup any previous remote logger hooks
	utils.RemoveRemoteLoggerHook()

	// setup device
	devices := createMockDialAndLightDevices("x01111111", "x02222222")
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	tasks := []settings.Task{store.DefaultRemoteLoggerTask()}

	store, cleanup, err := utils_test.CreateStoreWithTasks(tasks)
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	appCfg := store.AppConfig()
	expectedEventName := "logger"

	index := 0
	handler := func(eventName string, data interface{}) error {

		message, err := json.Marshal(data)
		if err != nil {
			t.Errorf("Failed to marshal message: %v", err.Error())
		}

		if eventName != expectedEventName {
			t.Errorf("event name is not correct want: %s got: %s", expectedEventName, eventName)
		}
		var logMessage logging.LogMessage
		err = json.Unmarshal(message, &logMessage)

		if err != nil {
			t.Errorf("Failed to unmarshal message: %v", err.Error())
		}

		if logMessage.Level == "debug" {
			t.Errorf("log level is debug and is unsupported	")
		}

		if strings.HasPrefix(logMessage.Message, "set loglevel:") {
			return nil
		}

		expectedLogLevel := "info"
		expectedLogMessage := "Remote hook enabled: true"
		if logMessage.Message != expectedLogMessage {
			t.Errorf("log message is not correct want: %s got: %s", expectedLogMessage, logMessage.Message)
		}

		if logMessage.Level != expectedLogLevel {
			t.Errorf("log level is not correct want: %s got: %s", expectedLogLevel, logMessage.Level)
		}
		index++

		return nil
	}

	// register mock remote logger
	remoteLogEmitter := mocks.NewMockRemoteLoggerEmitter(handler)
	utils.RegisterRemoteLoggerHook(remoteLogEmitter)

	controllers.RegisterHubController(ws, store, mqtt)

	// find a way to test the remote logger
	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo

	expectedEnabledMessages := 5
	testCases := []bool{true, false, true, false, true, false, true, false, true, false}
	for _, enabled := range testCases {

		logger := settings.NewLoggerConfig(enabled, "info")
		appCfg.SaveLoggerConfig(logger)
		if enabled {
			utils.LogInfo("Remote hook enabled: true")
		}
		time.Sleep(100 * time.Millisecond)
	}

	if index != expectedEnabledMessages {
		t.Errorf("expected %d messages got %d", expectedEnabledMessages, index)
	}
}

func TestHubLoggerSettingsSaveStreamsDebug(t *testing.T) {
	utils.RemoveRemoteLoggerHook()
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})

	appStore, cleanup, err := utils_test.CreateStoreWithTasks([]settings.Task{store.DefaultRemoteLoggerTask()})
	if err != nil {
		t.Fatalf("CreateStoreWithTasks failed: %v", err)
	}
	defer cleanup()

	var mu sync.Mutex
	var messages []logging.LogMessage
	utils.RegisterRemoteLoggerHook(mocks.NewMockRemoteLoggerEmitter(func(_ string, data interface{}) error {
		payload, ok := data.(logging.LogMessage)
		if !ok {
			return errors.New("unexpected logger payload type")
		}
		if strings.HasPrefix(payload.Message, "remote-debug-check") {
			mu.Lock()
			messages = append(messages, payload)
			mu.Unlock()
		}
		return nil
	}))

	if _, err := appStore.AppConfig().SaveLoggerConfig(settings.NewLoggerConfig(true, "debug")); err != nil {
		t.Fatalf("SaveLoggerConfig failed: %v", err)
	}
	utils.LogTrace("remote-debug-check-trace")
	utils.LogDebug("remote-debug-check-debug")

	mu.Lock()
	defer mu.Unlock()
	if len(messages) != 1 || messages[0].Level != "debug" || messages[0].Message != "remote-debug-check-debug" {
		t.Fatalf("streamed messages = %+v, want one debug message", messages)
	}
}

func TestHubTriggersRemoteLogger(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}
	wg := sync.WaitGroup{}
	// cleanup any previous remote logger hooks
	utils.RemoveRemoteLoggerHook()

	// setup device
	devices := createMockDialAndLightDevices("x01111111", "x02222222")
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	dialDevice := devices[0]
	lightDevice := devices[1]

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	expectedEventName := "logger"
	expectedRemoteLogMessages := []logging.LogMessage{
		{Level: "info", Message: "device [x02222222] Attic light is online"},
		{Level: "info", Message: "device [x01111111] Dial button is online"},
	}

	index := 0
	handler := func(eventName string, data interface{}) error {

		message, err := json.Marshal(data)
		if err != nil {
			t.Errorf("Failed to marshal message: %v", err.Error())
		}

		if eventName != expectedEventName {
			t.Errorf("event name is not correct want: %s got: %s", expectedEventName, eventName)
		}
		var logMessage logging.LogMessage
		err = json.Unmarshal(message, &logMessage)

		if err != nil {
			t.Errorf("Failed to unmarshal message: %v", err.Error())
		}

		if logMessage.Level == "debug" {
			t.Errorf("log level is debug and is unsupported	")
		}

		expectedRemoteLogMessage := expectedRemoteLogMessages[index]
		if logMessage.Message != expectedRemoteLogMessage.Message {
			t.Errorf("log message is not correct want: %s got: %s", expectedRemoteLogMessage.Message, logMessage.Message)
		}

		if logMessage.Level != expectedRemoteLogMessage.Level {
			t.Errorf("log level is not correct want: %s got: %s", expectedRemoteLogMessage.Level, logMessage.Level)
		}
		index++

		wg.Done()
		return nil
	}

	// register mock remote logger
	remoteLogEmitter := mocks.NewMockRemoteLoggerEmitter(handler)
	utils.RegisterRemoteLoggerHook(remoteLogEmitter)

	controllers.RegisterHubController(ws, store, mqtt)

	// find a way to test the remote logger
	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo

	utils.EnableRemoteLoggerHook(true)

	wg.Add(1)
	// publish light device
	payload := map[string]any{"brightness": 10.0, "color_temp": 100}
	mqtt.Publish(lightDevice.FriendlyName, payload)
	wg.Wait()

	wg.Add(1)
	// publish dial button device
	payload = map[string]any{"action": "button_2_hold"}
	mqtt.Publish(dialDevice.FriendlyName, payload)
	wg.Wait()

	utils.EnableRemoteLoggerHook(false)

	if index != len(expectedRemoteLogMessages) {
		t.Errorf("expected %d log messages, got %d", len(expectedRemoteLogMessages), index)
	}
}

func TestProcessorStoresMetricsForNewNonBridgeDevice(t *testing.T) {
	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	allDevices := createMockDialAndLightDevices("x01111111", "0x02222222")

	dialDevice := allDevices[0]
	lightDevice := allDevices[1]
	deviceBridgeList := utils_test.CreateBridgeInfoList([]*devices.Device{dialDevice})

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	appCfg := store.AppConfig()
	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	// note:
	// update dial button device - This should NOT be stored as metrics
	payload := map[string]any{"action": "button_2_hold"}
	mqtt.Publish(dialDevice.FriendlyName, payload)
	time.Sleep(500 * time.Millisecond)

	// note:
	// publish new device that is not in Bridge - eg via HTTP . it will be registered here and generate new Id
	payload = map[string]any{"brightness": 10.0, "color_temp": 100}
	mqtt.Publish(lightDevice.FriendlyName, payload)

	time.Sleep(500 * time.Millisecond)
	d, err := store.FindDeviceByFriendlyName("Attic light")
	if err != nil {
		t.Fatalf("device not found. err %v ", err)
	}

	// enable metrics for light device.
	cfg, err := appCfg.GetDeviceConfig(d.Id)
	if err != nil {
		t.Fatalf("device not found. err %v ", err)
	}
	cfg.MetricsEnabled = true
	cfg.DebounceOverrides = map[string]*utils.TimeInterval{
		"brightness": utils.IntervalFromMilliseconds(10),
		"color_temp": utils.IntervalFromMilliseconds(10),
	}
	appCfg.SetDeviceConfigOverrides(cfg)
	time.Sleep(500 * time.Millisecond)

	// note:
	// publish new device again- This SHOULD be stored as metrics NOW
	payload = map[string]any{"brightness": 20.0, "color_temp": 110.0}
	mqtt.Publish(d.FriendlyName, payload)
	time.Sleep(500 * time.Millisecond)

	from := time.Now().Add(-time.Minute * 2).UTC()
	to := time.Now().UTC()
	lightMetrics, err := store.ViewMetrics(d, from, to)
	if err != nil {
		t.Fatalf("ViewMetrics failed. err %v ", err)
	}

	// assert exposes
	if len(lightMetrics.Exposes) != 2 {
		t.Fatalf("size mismatch want %v got %v", 2, len(lightMetrics.Exposes))
	}

	expectedValues := map[string]float32{
		"brightness": 20.0,
		"color_temp": 110.0,
	}

	for _, gotExpose := range lightMetrics.Exposes {
		if gotExpose.GetType() != "numeric" {
			t.Errorf("invalid expose type %v: ", gotExpose.GetType())
			continue
		}

		numericExpose := metrics.ToNumericExposeResults(gotExpose)
		expectedValue, ok := expectedValues[numericExpose.Name]
		if !ok {
			t.Fatalf("unexpected expose name %v", numericExpose.Name)
		}
		if len(numericExpose.Data) != 1 {
			t.Fatalf("size mismatch want %v got %v", 1, len(numericExpose.Data))
		}
		if numericExpose.Data[0].Y != expectedValue {
			t.Fatalf("name mismatch want %v value %v got %v", numericExpose.Name, expectedValue, numericExpose.Data[0].Y)
		}
	}

}

func TestHubSaveDeviceConfigOverrides(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	appCfg := store.AppConfig()
	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	configs := []*settings.DeviceConfig{}
	for id, device := range devices {
		cfg, err := appCfg.GetDeviceConfig(device.Id)
		if err != nil {
			t.Fatalf("device not found. err %v ", err)
		}
		// update values and store for assertions
		cfg.Disabled = true
		cfg.MetricsEnabled = true

		// set debounce overrides
		cfg.DebounceOverrides = map[string]*utils.TimeInterval{}
		for _, expose := range device.Exposes {
			cfg.DebounceOverrides[expose.Name] = utils.IntervalFromMinutes(id + 1)
		}

		appCfg.SetDeviceConfigOverrides(cfg)
		configs = append(configs, cfg)
	}

	// assert new stored values
	for id, device := range devices {
		cfg, err := appCfg.GetDeviceConfig(device.Id)
		if err != nil {
			t.Fatalf("device not found. err %v ", err)
		}
		if configs[id].Disabled != cfg.Disabled {
			t.Fatalf("disabled mismatch want %v got %v", configs[id].Disabled, cfg.Disabled)
		}
		if configs[id].MetricsEnabled != cfg.MetricsEnabled {
			t.Fatalf("metricsEnabled mismatch want %v got %v", configs[id].MetricsEnabled, cfg.MetricsEnabled)
		}
		if len(configs[id].DebounceOverrides) != len(cfg.DebounceOverrides) {
			t.Fatalf("debounceOverrides mismatch want %v got %v", len(configs[id].DebounceOverrides), len(cfg.DebounceOverrides))
		}
		for name, debounce := range configs[id].DebounceOverrides {
			if debounce.Unit != cfg.DebounceOverrides[name].Unit {
				t.Fatalf("debounceOverrides.Unit mismatch want %v got %v", debounce.Unit, cfg.DebounceOverrides[name].Unit)
			}
			if debounce.Value != cfg.DebounceOverrides[name].Value {
				t.Fatalf("debounceOverrides.Value mismatch want %v got %v", debounce.Value, cfg.DebounceOverrides[name].Value)
			}
		}
	}
}

func TestHubDeletesDeviceConfigOverride(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	appCache := store.AppConfig()
	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	for _, device := range devices {
		cfg, err := appCache.GetDeviceConfig(device.Id)
		if err != nil {
			t.Fatalf("device not found. err %v ", err)
		}
		// update values and store for assertions
		cfg.Disabled = true
		cfg.MetricsEnabled = true
		cfg.DebounceOverrides = map[string]*utils.TimeInterval{}
		// Use explicit expose names to avoid map iteration randomness
		switch device.Id {
		case dialDevice.Id:
			cfg.DebounceOverrides["action"] = utils.IntervalFromMinutes(1)
			cfg.DebounceOverrides["action_time"] = utils.IntervalFromMinutes(2)
		case lightDevice.Id:
			cfg.DebounceOverrides["brightness"] = utils.IntervalFromMinutes(1)
			cfg.DebounceOverrides["color_temp"] = utils.IntervalFromMinutes(2)
		}
		appCache.SetDeviceConfigOverrides(cfg)
		time.Sleep(200 * time.Millisecond)

	}

	// assert config override exists
	cfg, err := appCache.GetDeviceConfig(dialDevice.Id)
	if err != nil {
		t.Fatalf("device not found. err %v ", err)
	}
	time.Sleep(100 * time.Millisecond)

	// expected device config values to match with expected overrides values

	expectedDisabled := true
	expectedMetricsEnabled := true
	if cfg.Disabled != expectedDisabled {
		t.Fatalf("invalid config override. want expectedDisabled %v got %v", expectedDisabled, cfg.Disabled)
	}
	if cfg.MetricsEnabled != expectedMetricsEnabled {
		t.Fatalf("invalid config override. want expectedMetricsEnabled %v got %v", expectedMetricsEnabled, cfg.MetricsEnabled)
	}

	// Assert specific values based on the deterministic setup above
	// "action" -> 1 minute from minutes(1)
	// "action_time" -> 2 minutes from minutes(2)

	actionDebounce, ok := cfg.DebounceOverrides["action"]
	if !ok {
		t.Fatalf("expected override for 'action'")
	}
	if actionDebounce.Value != 1 {
		t.Fatalf("debounceOverrides.Value mismatch want 1 got %v", actionDebounce.Value)
	}

	timeDebounce, ok := cfg.DebounceOverrides["action_time"]
	if !ok {
		t.Fatalf("expected override for 'action_time'")
	}
	if timeDebounce.Value != 2 {
		t.Fatalf("debounceOverrides.Value mismatch want 2 got %v", timeDebounce.Value)
	}

	err = appCache.DeleteDeviceConfigOverrides(dialDevice.Id)
	if err != nil {
		t.Fatalf("device not found. err %v ", err)
	}

	// Wait for the deletion to be processed
	time.Sleep(200 * time.Millisecond)

	cfg, err = appCache.GetDeviceConfig(dialDevice.Id)
	if err != nil {
		t.Fatalf("device not found. err %v ", err)
	}

	// load appconfig to gt device defaults
	app, err := appCache.LoadAppConfig()
	if err != nil {
		t.Fatalf("app not found. err %v ", err)
	}
	// assert device config has default values
	defaults := app.Hub.Devices.Defaults
	if cfg.Disabled != defaults.Disabled {
		t.Fatalf("invalid config override. want expectedDisabled %v got %v", defaults.Disabled, cfg.Disabled)
	}
	if cfg.MetricsEnabled != defaults.MetricsEnabled {
		t.Fatalf("invalid config override. want expectedMetricsEnabled %v got %v", defaults.MetricsEnabled, cfg.MetricsEnabled)
	}

	if cfg.DebounceOverrides != nil {
		t.Fatalf("debounceOverrides should be nil")
	}

	if !reflect.DeepEqual(cfg.DefaultDebounceByCategory, defaults.DefaultDebounceByCategory) {
		t.Fatalf("invalid config override. want expectedDefaultDebounceByCategory %v got %v", defaults.DefaultDebounceByCategory, cfg.DefaultDebounceByCategory)
	}
}

func TestHubSaveDeviceConfigDefaults(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	appCache := store.AppConfig()
	app, err := appCache.LoadAppConfig()
	if err != nil {
		t.Fatalf("app not found. err %v ", err)
	}
	// assert that device config has expcted default values
	expectedDefaults := settings.DefaultDeviceConfig()
	deviceDefaults := app.Hub.Devices.Defaults

	if expectedDefaults.Disabled != deviceDefaults.Disabled && expectedDefaults.MetricsEnabled != deviceDefaults.MetricsEnabled {
		t.Fatalf("invalid config override. want expectedDisabled %v got %v", expectedDefaults.Disabled, deviceDefaults.Disabled)
		t.Fatalf("invalid config override. want expectedMetricsEnabled %v got %v", expectedDefaults.MetricsEnabled, deviceDefaults.MetricsEnabled)
	}

	if !reflect.DeepEqual(expectedDefaults.DebounceOverrides, deviceDefaults.DebounceOverrides) {
		t.Fatalf("invalid config override. want expectedDebounceOverrides %v got %v", expectedDefaults.DebounceOverrides, deviceDefaults.DebounceOverrides)
	}
	if !reflect.DeepEqual(expectedDefaults.DefaultDebounceByCategory, deviceDefaults.DefaultDebounceByCategory) {
		t.Fatalf("invalid config override. want expectedDefaultDebounceByCategory %v got %v", expectedDefaults.DefaultDebounceByCategory, deviceDefaults.DefaultDebounceByCategory)
	}

	// update device config defaults
	expectedNewdDeviceDeufalts := &settings.DeviceConfig{
		Disabled:       true,
		MetricsEnabled: true,
		DefaultDebounceByCategory: map[bridge.ExposeCategory]*utils.TimeInterval{
			bridge.ConfigCategory:      utils.IntervalFromMilliseconds(1000),
			bridge.MeasurementCategory: utils.IntervalFromMinutes(6),
		},
	}

	appCache.SetDeviceConfigDefaults(expectedNewdDeviceDeufalts)

	// assert that device config has expcted updated default values
	app, err = appCache.LoadAppConfig()
	if err != nil {
		t.Fatalf("app not found. err %v ", err)
	}
	deviceDefaults = app.Hub.Devices.Defaults
	if expectedNewdDeviceDeufalts.Disabled != deviceDefaults.Disabled && expectedNewdDeviceDeufalts.MetricsEnabled != deviceDefaults.MetricsEnabled {
		t.Fatalf("invalid config override. want expectedDisabled %v got %v", expectedNewdDeviceDeufalts.Disabled, deviceDefaults.Disabled)
		t.Fatalf("invalid config override. want expectedMetricsEnabled %v got %v", expectedNewdDeviceDeufalts.MetricsEnabled, deviceDefaults.MetricsEnabled)
	}

	if !reflect.DeepEqual(expectedNewdDeviceDeufalts.DebounceOverrides, deviceDefaults.DebounceOverrides) {
		t.Fatalf("invalid config override. want expectedDebounceOverrides %v got %v", expectedNewdDeviceDeufalts.DebounceOverrides, deviceDefaults.DebounceOverrides)
	}

	if !reflect.DeepEqual(expectedNewdDeviceDeufalts.DefaultDebounceByCategory, deviceDefaults.DefaultDebounceByCategory) {
		t.Fatalf("invalid config override. want expectedDefaultDebounceByCategory %v got %v", expectedNewdDeviceDeufalts.DefaultDebounceByCategory, deviceDefaults.DefaultDebounceByCategory)
	}
}

func TestQueryServiceReturnsLatestMetrics(t *testing.T) {
	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	mockClock := mocks.NewMockClock(func() time.Time {
		return time.Now().UTC()
	})

	appConfig := settings.NewAppConfig()
	deviceConfig := settings.NewDeviceConfig("x02222222")
	deviceConfig.MetricsEnabled = true
	deviceConfig.DebounceOverrides = map[string]*utils.TimeInterval{
		"brightness": utils.IntervalFromMilliseconds(0),
	}
	appConfig.AddDeviceConfig(deviceConfig)

	store, cleanup, err := utils_test.CreateFileStoreWithAppConfig(appConfig, mockClock)
	if err != nil {
		t.Fatalf("CreateFileStoreWithAppConfig failed. err %v ", err)
	}
	defer cleanup()

	devices := createMockDialAndLightDevices("x01111111", "x02222222")
	lightDevice := devices[1]
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices)

	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	require.Eventually(t, func() bool {
		_, err := store.FindDeviceById(lightDevice.Id)
		return err == nil
	}, hubharness.Timeout, time.Millisecond, "bridge did not register the light")

	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	queryService := metricsservice.NewQueryService(store)
	allSamples := metricsquery.MetricsQueryRequest{
		DeviceIds:   []string{lightDevice.Id},
		Exposes:     []string{"brightness"},
		Time:        metrics.TimeQuery{From: base, To: base.Add(5 * time.Minute)},
		Aggregation: metrics.AggNone,
	}

	brightnessValues := []float64{5, 10, 15, 20, 25}
	for i, value := range brightnessValues {
		timestamp := base.Add(time.Duration(i+1) * time.Minute)
		mockClock.SetMockTime(timestamp)
		mqtt.Publish(lightDevice.FriendlyName, map[string]any{"brightness": value})
		// MQTT queues work asynchronously. Keep the clock fixed until this sample
		// is persisted, otherwise later writes can share a key and overwrite it.
		require.Eventually(t, func() bool {
			responses, err := queryService.Query(context.Background(), allSamples)
			if err != nil || responses == nil || len(*responses) != 1 || len((*responses)[0].Values) != 1 {
				return false
			}
			values, ok := (*responses)[0].Values[0].Value.([]*metrics.NumericValue)
			return ok && len(values) == i+1 && values[i].X == timestamp.UnixMilli() && values[i].Y == float32(value)
		}, hubharness.Timeout, time.Millisecond, "brightness sample %d was not persisted at %s", i, timestamp)
	}

	testCases := []struct {
		name   string
		req    metricsquery.MetricsQueryRequest
		assert func(t *testing.T, responses *[]metricsquery.MetricsQueryResponse)
	}{
		{
			name: "latest desc limit",
			req: metricsquery.MetricsQueryRequest{
				DeviceIds: []string{lightDevice.Id},
				Exposes:   []string{"brightness"},
				Time: metrics.TimeQuery{
					From: base,
					To:   base.Add(5 * time.Minute),
				},
				Aggregation: metrics.AggNone,
				Limit:       1,
				SortDesc:    true,
			},
			assert: func(t *testing.T, responses *[]metricsquery.MetricsQueryResponse) {
				values := requireNumericValues(t, responses)
				if len(values) != 1 {
					t.Fatalf("expected 1 value, got %d", len(values))
				}
				if values[0].Y != 25.0 {
					t.Fatalf("expected latest brightness 25.0 got %v", values[0].Y)
				}
				if values[0].X != base.Add(5*time.Minute).UnixMilli() {
					t.Fatalf("unexpected timestamp %v", values[0].X)
				}
			},
		},
		{
			name: "oldest asc limit",
			req: metricsquery.MetricsQueryRequest{
				DeviceIds: []string{lightDevice.Id},
				Exposes:   []string{"brightness"},
				Time: metrics.TimeQuery{
					From: base,
					To:   base.Add(5 * time.Minute),
				},
				Aggregation: metrics.AggNone,
				Limit:       1,
				SortDesc:    false,
			},
			assert: func(t *testing.T, responses *[]metricsquery.MetricsQueryResponse) {
				values := requireNumericValues(t, responses)
				if len(values) != 1 {
					t.Fatalf("expected 1 value, got %d", len(values))
				}
				if values[0].Y != 5.0 {
					t.Fatalf("expected oldest brightness 5.0 got %v", values[0].Y)
				}
				if values[0].X != base.Add(1*time.Minute).UnixMilli() {
					t.Fatalf("unexpected timestamp %v", values[0].X)
				}
			},
		},
		{
			name: "count aggregation",
			req: metricsquery.MetricsQueryRequest{
				DeviceIds: []string{lightDevice.Id},
				Exposes:   []string{"brightness"},
				Time: metrics.TimeQuery{
					From: base,
					To:   base.Add(5 * time.Minute),
				},
				Aggregation: metrics.AggCount,
				Limit:       1,
				SortDesc:    true,
			},
			assert: func(t *testing.T, responses *[]metricsquery.MetricsQueryResponse) {
				if len(*responses) != 1 || len((*responses)[0].Values) != 1 {
					t.Fatalf("expected 1 response and 1 value, got %+v", responses)
				}
				count, ok := (*responses)[0].Values[0].Value.(int)
				if !ok {
					t.Fatalf("unexpected count type: %T", (*responses)[0].Values[0].Value)
				}
				if count != 5 {
					t.Fatalf("expected count 5 got %v", count)
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			responses, err := queryService.Query(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("Query failed. err %v ", err)
			}
			tc.assert(t, responses)
		})
	}
}

func requireNumericValues(t *testing.T, responses *[]metricsquery.MetricsQueryResponse) []*metrics.NumericValue {
	t.Helper()

	if len(*responses) != 1 || len((*responses)[0].Values) != 1 {
		t.Fatalf("expected 1 response and 1 value, got %+v", responses)
	}

	values, ok := (*responses)[0].Values[0].Value.([]*metrics.NumericValue)
	if !ok {
		t.Fatalf("unexpected value type: %T", (*responses)[0].Values[0].Value)
	}

	return values
}

func metricSampleCount(result *metrics.DeviceMetricsResult) int {
	if result == nil {
		return 0
	}
	for _, expose := range result.Exposes {
		if expose.GetType() == "numeric" {
			return len(metrics.ToNumericExposeResults(expose).Data)
		}
	}
	return 0
}

func TestProcessorStoresMetricsForExistingDevice(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	appCfg := store.AppConfig()
	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	//  SETUP END

	var cfg *settings.DeviceConfig
	deadline := time.Now().Add(5 * time.Second)
	for {
		cfg, err = appCfg.GetDeviceConfig("x01111111")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for dial device configuration: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// enable metrics for dial device
	cfg.MetricsEnabled = true
	cfg.DebounceOverrides = map[string]*utils.TimeInterval{
		"action_time": utils.IntervalFromMilliseconds(0),
	}
	appCfg.SetDeviceConfigOverrides(cfg)

	// publish light device
	payload := map[string]any{"brightness": 10.0, "color_temp": 100}
	mqtt.Publish(lightDevice.FriendlyName, payload)

	// // publish dial button device
	payload = map[string]any{"action": "button_2_hold"}
	mqtt.Publish(dialDevice.FriendlyName, payload)

	time.Sleep(50 * time.Millisecond)

	numTriggers := 5
	from := time.Now().Add(-time.Minute)

	for i := 0; i < numTriggers; i++ {

		action_time := float64(10 + (i * 2))
		payload = map[string]any{"action": "dial_rotate_left_slow", "action_direction": "left", "action_time": action_time, "action_type": "step"}
		//payload = map[string]any{"action_time": action_time}
		mqtt.Publish(dialDevice.FriendlyName, payload)
		time.Sleep(100 * time.Millisecond)
	}

	// The mock/template pipeline enqueues updates on a device lane. Poll for the
	// persisted samples instead of assuming the final enqueue completed by the last sleep.
	// Before the first metrics write the database has no metrics bucket yet, so that
	// specific "not found" is a retryable empty state rather than a terminal failure.
	var dialMetrics *metrics.DeviceMetricsResult
	sampleDeadline := time.Now().Add(5 * time.Second)
	for {
		dialMetrics, err = store.ViewMetrics(dialDevice, from, time.Now())
		if err == nil && metricSampleCount(dialMetrics) >= numTriggers {
			break
		}
		if err != nil && !errors.Is(err, berrors.ErrBucketNotFound) {
			t.Fatalf("ViewMetrics failed. err %v ", err)
		}
		if time.Now().After(sampleDeadline) {
			t.Fatalf("timed out waiting for %d dial samples; last result = %+v err = %v", numTriggers, dialMetrics, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	for idx, gotExpose := range dialMetrics.Exposes {
		if gotExpose.GetType() == "numeric" {
			numericExpose := metrics.ToNumericExposeResults(gotExpose)
			if numericExpose.Name != "action_time" {
				t.Fatalf("name mismatch want action_time got %v", numericExpose.Name)
			}
			if len(numericExpose.Data) != numTriggers {
				t.Fatalf("size mismatch want %v got %v", numTriggers, len(numericExpose.Data))
			}

			for i, v := range numericExpose.Data {
				action_time := float32(10 + (i * 2))

				if v.Y != action_time {
					t.Fatalf("value mismatch want %v got %v", action_time, v.X)
				}
			}

		} else if gotExpose.GetType() == "enum" {

			timeRangeExport := metrics.ToTimeRangeExposeResults(gotExpose)
			if timeRangeExport.Name != "action" {
				t.Fatalf("name mismatch want action got %v", timeRangeExport.Name)
			}
			if idx == 0 {
				if timeRangeExport.Data[0].X != "button_2_hold" {
					t.Fatalf("size mismatch want %v got %v", "button_2_hold", timeRangeExport.Data[0].X)
				}
				if timeRangeExport.Data[1].X != "dial_rotate_left_slow" {
					t.Fatalf("size mismatch want %v got %v", "dial_rotate_left_slow", timeRangeExport.Data[1].X)
				}

			}
			continue
		} else {
			t.Errorf("invalid expose type %v: ", gotExpose.GetType())
		}
	}

	// assert second expose results
	_, err = store.ViewMetrics(lightDevice, from, time.Now())
	if err == nil {
		t.Fatalf("found light device metrics. It should not be stored")
	}
}

func TestImportDashboardGroupsMessage(t *testing.T) {
	wg := sync.WaitGroup{}
	wg.Add(1)

	// we dont need tasks here just using it as it using valid settings repo
	bridgeInfoFile := filepath.Join("../../../docs", "device_bridge.json")
	data, err := os.ReadFile(bridgeInfoFile)
	if err != nil {
		t.Fatal("Error reading file:", err)
		return
	}
	bridgeInfoes, err := devices.LoadBridgeDevices(data)
	if err != nil {
		t.Fatal("Error parsing bridge info data:", err)
		return
	}

	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()

	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(bridgeInfoes)

	broadcastHandler := func(eventName string, data interface{}) error {

		if eventName != ws.ImportDashboardGroups {
			t.Fatalf("invalid event name want %v got %v", ws.ImportDashboardGroups, eventName)
			return fmt.Errorf("invalid event name %v", eventName)
		}

		req := map[string]*settings.DashboardGroup{}
		bytes, _ := json.Marshal(data)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnImportDashboardGroups failed. Invalid payload type : %v ", err.Error())
		}

		// validate request
		for _, group := range req {
			for _, devGroup := range group.DeviceGroup {
				_, err := registrar.LookupById(devGroup.DeviceId)

				if err != nil {
					t.Fatalf("OnImportDashboardGroups failed. Invalid device id %v : %v ", devGroup.DeviceId, err.Error())
					return fmt.Errorf("OnImportDashboardGroups failed. Invalid expose id : %v ", err.Error())
				}
			}

		}
		err = cfg.ImportDashboardGroups(req)
		wg.Done()

		return err
	}

	eventHub.SetMockBroadcastEvent(broadcastHandler)
	controllers.RegisterHubController(eventHub, store, mqtt)

	// create new expose group
	newGroup := settings.NewDashboardGroup("Test Area 1")
	newGroup.AddDeviceExpose("0x000000000000000e", "brightness")
	newGroup.AddDeviceExpose("0x000000000000000d", "action")
	newGroup.AddDeviceExpose("0x0000000000000013", "presence")
	newGroup.AddDeviceExpose("0x0000000000000013", "illuminance")

	newGroup2 := settings.NewDashboardGroup("Test Area 3 group")
	newGroup2.AddDeviceExpose("0x0000000000000005", "temperature")
	newGroup2.AddDeviceExpose("0x0000000000000014", "alarm")
	newGroup2.AddDeviceExpose("0x0000000000000011", "energy")

	wantDashboardGroups := map[string]*settings.DashboardGroup{
		"Test Area 1":       newGroup,
		"Test Area 3 group": newGroup2,
	}
	eventHub.Broadcast(ws.ImportDashboardGroups, wantDashboardGroups)
	wg.Wait()

	c, _ := cfg.LoadAppConfig()

	if len(c.Hub.DashboardGroups) != 2 {
		t.Fatalf("want %v got %v", 2, len(c.Hub.DashboardGroups))
	}

	utils_test.CompareDashboardGroups(t, c.Hub.DashboardGroups, wantDashboardGroups)
}

func TestSaveDashboardGroupIsValidated(t *testing.T) {

	wg := sync.WaitGroup{}
	wg.Add(1)
	// we dont need tasks here just using it as it using valid settings repo
	bridgeInfoFile := filepath.Join("../../../docs", "device_bridge.json")
	data, err := os.ReadFile(bridgeInfoFile)
	if err != nil {
		t.Fatal("Error reading file:", err)
		return
	}
	bridgeInfoes, err := devices.LoadBridgeDevices(data)
	if err != nil {
		t.Fatal("Error parsing bridge info data:", err)
		return
	}

	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()

	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(bridgeInfoes)

	// for now replicate the hub-controller logic handling this until we can mock the event hub
	broadcastHandler := func(eventName string, data interface{}) error {

		if eventName != ws.SaveDashboardGroup {
			t.Fatalf("invalid event name want %v got %v", ws.SaveDashboardGroup, eventName)
			return fmt.Errorf("invalid event name %v", eventName)
		}

		req := &settings.DashboardGroup{}
		bytes, _ := json.Marshal(data)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnSaveDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		// validate request
		for id := range req.DeviceGroup {
			_, err := registrar.LookupById(id)

			if err != nil {
				t.Fatalf("OnSaveDashboardGroup failed. Invalid device id : %v ", err.Error())
				return fmt.Errorf("OnSaveEOnSaveDashboardGroupxposeGroup failed. Invalid expose id : %v ", err.Error())
			}
		}

		err = cfg.SaveDashboardGroup(req)
		if err != nil {
			t.Fatalf("OnSaveDashboardGroup failed. %v ", err.Error())
			return fmt.Errorf("OnSaveDashboardGroup failed. %v ", err.Error())
		}

		wg.Done()
		return nil
	}
	eventHub.SetMockBroadcastEvent(broadcastHandler)
	controllers.RegisterHubController(eventHub, store, mqtt)

	// create new expose group
	newGroup := settings.NewDashboardGroup("Test Area 1")
	newGroup.AddDeviceExpose("0x000000000000000e", "brightness")
	newGroup.AddDeviceExpose("0x000000000000000d", "action")
	newGroup.AddDeviceExpose("0x0000000000000013", "presence")
	newGroup.AddDeviceExpose("0x0000000000000013", "illuminance")

	eventHub.Broadcast(ws.SaveDashboardGroup, newGroup)
	wg.Wait()

	c, _ := cfg.LoadAppConfig()

	if len(c.Hub.DashboardGroups) != 1 {
		t.Fatalf("want %v got %v", 1, len(c.Hub.DashboardGroups))
	}

	for _, group := range c.Hub.DashboardGroups {
		if group.Name != newGroup.Name {
			t.Fatalf("want %v got %v", newGroup.Name, group.Name)
		}
		for id, expose := range group.DeviceGroup {

			if newGroup.DeviceGroup[id].DeviceId != expose.DeviceId {
				t.Fatalf("want %v got %v", expose.DeviceId, newGroup.DeviceGroup[id].DeviceId)
			}
		}
	}
}

func TestRenameDashboardGroup(t *testing.T) {

	wg := sync.WaitGroup{}
	wg.Add(1)
	// we dont need tasks here just using it as it using valid settings repo
	bridgeInfoFile := filepath.Join("../../../docs", "device_bridge.json")
	data, err := os.ReadFile(bridgeInfoFile)
	if err != nil {
		t.Fatal("Error reading file:", err)
		return
	}
	bridgeInfoes, err := devices.LoadBridgeDevices(data)
	if err != nil {
		t.Fatal("Error parsing bridge info data:", err)
		return
	}

	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	newGroup := settings.NewDashboardGroup("Test Area 1")
	newGroup.AddDeviceExpose("0x000000000000000e", "brightness")
	newGroup.AddDeviceExpose("0x000000000000000d", "action")
	newGroup.AddDeviceExpose("0x0000000000000013", "presence")
	newGroup.AddDeviceExpose("0x0000000000000013", "illuminance")

	cfg.SaveDashboardGroup(newGroup)
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()

	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(bridgeInfoes)

	// for now replicate the hub-controller logic handling this until we can mock the event hub
	broadcastHandler := func(eventName string, data interface{}) error {

		if eventName != ws.RenameDashboardGroup {
			t.Fatalf("invalid event name want %v got %v", ws.RenameDashboardGroup, eventName)
			return fmt.Errorf("invalid event name %v", eventName)
		}

		req := &devices.DashboardGroupRenameRequest{}
		bytes, _ := json.Marshal(data)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return fmt.Errorf("OnRenameDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		dashgroup, err := cfg.RenameDashboardGroup(req.OldName, req.NewName)
		if err != nil {
			t.Fatalf("OnRenameDashboardGroup failed. %v ", err.Error())
			return fmt.Errorf("OnRenameDashboardGroup failed. %v ", err.Error())
		}

		if dashgroup.Name != req.NewName {
			t.Fatalf("OnRenameDashboardGroup failed. name mismatch want %v got %v ", req.NewName, dashgroup.Name)
		}

		for id, expose := range dashgroup.DeviceGroup {

			if newGroup.DeviceGroup[id].DeviceId != expose.DeviceId {
				t.Fatalf("want %v got %v", expose.DeviceId, newGroup.DeviceGroup[id].DeviceId)
			}
		}

		wg.Done()
		return nil
	}

	eventHub.SetMockBroadcastEvent(broadcastHandler)
	controllers.RegisterHubController(eventHub, store, mqtt)

	req := &devices.DashboardGroupRenameRequest{}
	req.OldName = "Test Area 1"
	req.NewName = "new Test Area 1"

	eventHub.Broadcast(ws.RenameDashboardGroup, req)
	wg.Wait()

	c, _ := cfg.LoadAppConfig()

	if len(c.Hub.DashboardGroups) != 1 {
		t.Fatalf("want %v got %v", 1, len(c.Hub.DashboardGroups))
	}

	for _, group := range c.Hub.DashboardGroups {
		if group.Name != "new Test Area 1" {
			t.Fatalf("want %v got %v", "new Test Area 1", group.Name)
		}

	}

}

func TestDeleteDashboardGroupRemovesGroup(t *testing.T) {

	wg := sync.WaitGroup{}
	wg.Add(1)
	// we dont need tasks here just using it as it using valid settings repo
	bridgeInfoFile := filepath.Join("../../../docs", "device_bridge.json")
	data, err := os.ReadFile(bridgeInfoFile)
	if err != nil {
		t.Fatal("Error reading file:", err)
		return
	}
	bridgeInfoes, err := devices.LoadBridgeDevices(data)
	if err != nil {
		t.Fatal("Error parsing bridge info data:", err)
		return
	}

	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	newGroup := settings.NewDashboardGroup("Test Area 1")
	newGroup.AddDeviceExpose("0x000000000000000e", "brightness")
	newGroup.AddDeviceExpose("0x000000000000000d", "action")
	newGroup.AddDeviceExpose("0x0000000000000013", "presence")
	newGroup.AddDeviceExpose("0x0000000000000013", "illuminance")

	cfg.SaveDashboardGroup(newGroup)
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()

	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(bridgeInfoes)

	// for now replicate the hub-controller logic handling this until we can mock the event hub
	broadcastHandler := func(eventName string, p interface{}) error {

		if eventName != ws.DeleteDashboardGroup {
			t.Fatalf("invalid event name want %v got %v", ws.SaveDashboardGroup, eventName)
			return fmt.Errorf("invalid event name %v", eventName)
		}

		bytes, _ := json.Marshal(p)
		payload := make(map[string]interface{})
		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			return fmt.Errorf("OnDeleteExposeGroup failed. Invalid payload type : %v ", err.Error())
		}

		id, ok := payload["groupName"].(string)
		if !ok {
			return fmt.Errorf("OnDeleteExposeGroup failed. Invalid payload type missing group id")
		}
		err = cfg.DeleteDashboardGroup(id)
		if err != nil {
			return fmt.Errorf("OnDeleteExposeGroup failed. %v ", err.Error())
		}

		wg.Done()
		return nil
	}
	eventHub.SetMockBroadcastEvent(broadcastHandler)
	controllers.RegisterHubController(eventHub, store, mqtt)

	payload := map[string]string{
		"groupName": "Test Area 1",
	}

	eventHub.Broadcast(ws.DeleteDashboardGroup, payload)
	wg.Wait()

	c, _ := cfg.LoadAppConfig()

	if len(c.Hub.DashboardGroups) != 0 {
		t.Fatalf("want %v got %v", 0, len(c.Hub.DashboardGroups))
	}
}

func TestProcessorAddsNewDevice(t *testing.T) {

	name := "device 1"
	store := utils_test.CreateStore()

	ws := &mocks.NopWsServer{}
	mqtt := &mocks.MockMqttClient{}

	controllers.RegisterHubController(ws, store, mqtt)
	mqtt.Publish(name, []byte(device1BatterySource))

	time.Sleep(500 * time.Millisecond)

	id := utils.HashName(name)
	device, err := store.FindDeviceById(id)
	if err != nil {
		t.Fatalf("FindDeviceById failed. err %v ", err)
	}
	if device == nil {
		t.Fatalf("want %s got %s", name, "nil")
	}

	if device.FriendlyName != name {
		t.Fatalf("want %s got %s", name, device.Id)
	}
}

func TestProcessorUpdatesExistingDevice(t *testing.T) {

	store := utils_test.CreateStore()

	ws := &mocks.NopWsServer{}
	mqtt := &mocks.MockMqttClient{}
	controllers.RegisterHubController(ws, store, mqtt)
	mqtt.Publish("device1", []byte(device1BatterySource))
	mqtt.Publish("device2", []byte(device2))
	mqtt.Publish("device2", []byte(device1BatterySource))

	time.Sleep(100 * time.Millisecond)
	name := "device2"
	id := utils.HashName(name)

	device, err := store.FindDeviceById(id)
	if err != nil {
		t.Fatalf("FindDeviceById failed. err %v ", err)
	}
	if device == nil {
		t.Fatalf("want %s got %s", "device", "nil")
	}

	if device.FriendlyName != name {
		t.Fatalf("want %s got %s", name, device.Id)
	}
}

func TestProcessorHandlesDeviceNoLastSeen(t *testing.T) {

	name := "device1"

	store := utils_test.CreateStore()

	ws := &mocks.NopWsServer{}
	mqtt := &mocks.MockMqttClient{}
	controllers.RegisterHubController(ws, store, mqtt)

	// The payload omits last_seen, so the device must fall back to the moment the report was
	// accepted. Ingress is asynchronous and the stamp is truncated to whole seconds, so compare
	// within a window instead of against a captured string: a second boundary falling between
	// publish and assertion used to fail this test while the product behaved correctly.
	earlyBound := time.Now().Truncate(time.Second)
	mqtt.Publish(name, []byte(device3NoLastSeen))

	id := utils.HashName(name)

	var device *devices.Device
	require.Eventually(t, func() bool {
		found, err := store.FindDeviceById(id)
		if err != nil || found == nil || found.FriendlyName != name {
			return false
		}
		if found.LastSeen == "" {
			return false
		}
		device = found
		return true
	}, hubharness.Timeout, 10*time.Millisecond, "device never recorded a last_seen")

	lastSeen, err := device.LastSeenTime()
	require.NoError(t, err, "last_seen %q is not RFC3339", device.LastSeen)
	require.False(t, lastSeen.Before(earlyBound), "last_seen %s predates the report", device.LastSeen)
	require.False(t, lastSeen.After(time.Now()), "last_seen %s is in the future", device.LastSeen)
}

func TestProcessorHandlesBridgePermitJoinwithActiveStateTimer(t *testing.T) {
	wg := sync.WaitGroup{}
	wg.Add(2)
	initial := make(chan struct{}, 1)

	var callbackCounter atomic.Int32

	// we dont need tasks here just using it as it using valid settings repo
	tasks := []settings.Task{}
	store, cleanup, err := utils_test.CreateStoreWithTasks(tasks)
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()
	broadcastHandler := func(eventName string, data interface{}) error {

		if eventName != ws.BridgePermitJoin {
			return nil
		}
		req := settings.BridgeConfig{}
		bytes, _ := json.Marshal(data)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			t.Fatalf("failed to unmarshal payload %v", err)
			return err
		}

		f := func(value bool) error {
			defer wg.Done()

			// we are expecting to hit it twice, once initally and another one from the timeout
			expectedValue := true
			if callbackCounter.Load() == 1 {
				expectedValue = false
			}
			if callbackCounter.Load() > 1 {
				t.Errorf("callbackCounter should be less than 2 got %v", callbackCounter.Load())
				return fmt.Errorf("failed")
			}

			if value != expectedValue {
				t.Errorf("want %v got %v", expectedValue, value)
				return fmt.Errorf("failed")
			}

			err := cfg.SaveBridgePermitJoin(value)
			if callbackCounter.Add(1) == 1 {
				initial <- struct{}{}
			}

			return err
		}

		mqttReq := hub.NewBridgePermitJoinRequest(&req, f)
		eventHub.Context().Enqueue(mqttReq)

		response := controllers.NewBridgeResponse()
		response.Status = "ok"
		response.Transaction = mqttReq.TransactionId
		response.Data["value"] = req.PermitJoin
		jsonPayload, _ := json.Marshal(response)

		mqtt.Publish("bridge/response/permit_join", jsonPayload)

		// simulate bridge response for permit join

		return nil
	}
	eventHub.SetMockBroadcastEvent(broadcastHandler)

	controllers.RegisterHubController(eventHub, store, mqtt)

	req := settings.NewBridgeConfig()
	req.PermitJoin = true
	req.TimeExpireAt.Value = 1 // 1 second expiration

	eventHub.Broadcast(ws.BridgePermitJoin, req)

	select {
	case <-initial:
	case <-time.After(5 * time.Second):
		t.Fatal("initial permit-join callback timed out")
	}

	// assert bridge permit join is set to true, from initial request callback
	bridgeConfig, err := cfg.LoadBridgeConfig()
	if err != nil {
		t.Fatalf("error loading bridge config %s", err.Error())
	}
	if bridgeConfig.PermitJoin != true {
		t.Fatalf("want %v got %v", true, bridgeConfig.PermitJoin)
	}

	wg.Wait()

	//  assert bridge permit join is set to false, from timeout callback
	bridgeConfig, err = cfg.LoadBridgeConfig()
	if err != nil {
		t.Fatalf("error loading bridge config %s", err.Error())
	}
	if bridgeConfig.PermitJoin != false {
		t.Fatalf("want %v got %v", false, bridgeConfig.PermitJoin)
	}
}

func TestProcessorHandlesBridgePermitJoinRejectRequestWhenActive(t *testing.T) {
	wg := sync.WaitGroup{}
	wg.Add(1)

	var callbackCounter atomic.Int32

	// we dont need tasks here just using it as it using valid settings repo
	tasks := []settings.Task{}
	store, cleanup, err := utils_test.CreateStoreWithTasks(tasks)
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := store.AppConfig()
	mqtt := &mocks.MockMqttClient{}

	eventHub := mocks.NewMockEventHub()
	broadcastHandler := func(eventName string, data interface{}) error {

		if eventName != ws.BridgePermitJoin {
			if callbackCounter.Load() == 3 && eventName == ws.OperationFailed {
				// we are expecting to hit it twice. counter is 3 as we have send success event from first call
				// second we should get back a failure event
				// as the event cannot start since its active
				wg.Done()
				return nil
			}

			return nil
		}
		req := settings.BridgeConfig{}
		bytes, _ := json.Marshal(data)
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			t.Fatalf("failed to unmarshal payload %v", err)
			return err
		}

		f := func(value bool) error {
			defer wg.Done()

			if callbackCounter.Load() > 1 {
				t.Errorf("callbackCounter should be less than 2 got %v", callbackCounter.Load())
				return fmt.Errorf("failed")
			}

			if value != true {
				t.Errorf("callback error: want %v got %v", true, value)
				return fmt.Errorf("failed")
			}

			err := cfg.SaveBridgePermitJoin(value)
			callbackCounter.Add(1)

			return err
		}

		mqttReq := hub.NewBridgePermitJoinRequest(&req, f)

		eventHub.Context().Enqueue(mqttReq)

		response := controllers.NewBridgeResponse()
		response.Status = "ok"
		response.Transaction = mqttReq.TransactionId
		response.Data["value"] = req.PermitJoin
		jsonPayload, _ := json.Marshal(response)

		callbackCounter.Add(1)
		mqtt.Publish("bridge/response/permit_join", jsonPayload)
		return nil
	}
	eventHub.SetMockBroadcastEvent(broadcastHandler)

	controllers.RegisterHubController(eventHub, store, mqtt)

	req := settings.NewBridgeConfig()
	req.PermitJoin = true
	req.TimeExpireAt.Value = 120 // 2 min second so we can reject second request

	// send first request
	eventHub.Broadcast(ws.BridgePermitJoin, req)

	wg.Wait()

	// assert bridge permit join is set to true, from initial request callback
	bridgeConfig, err := cfg.LoadBridgeConfig()
	if err != nil {
		t.Fatalf("error loading bridge config %s", err.Error())
	}
	if bridgeConfig.PermitJoin != true {
		t.Fatalf("error loading BridgeConfig PermitJoin: want %v got %v", true, bridgeConfig.PermitJoin)
	}

	wg.Wait()

	// Register the completion before the request can invoke its callback.
	wg.Add(1)
	eventHub.Broadcast(ws.BridgePermitJoin, req)

	//  assert bridge permit join is still set to true,
	bridgeConfig, err = cfg.LoadBridgeConfig()
	if err != nil {
		t.Fatalf("error loading bridge config %s", err.Error())
	}
	if bridgeConfig.PermitJoin != true {
		t.Fatalf("want %v got %v", true, bridgeConfig.PermitJoin)
	}

	wg.Wait()
}

func TestNewDeviceExposeValuesAreBroadcastedOnly(t *testing.T) {

	bridgeInfoFile := filepath.Join("../../../docs", "device_bridge.json")
	data, err := os.ReadFile(bridgeInfoFile)
	if err != nil {
		t.Fatal("Error reading file:", err)
		return
	}
	bridgeInfoes, err := devices.LoadBridgeDevices(data)
	if err != nil {
		t.Fatal("Error parsing bridge info data:", err)
		return
	}

	repo := repository.NewMemoryDeviceRepo()
	store := utils_test.CreateStoreFromDeviceRepo(repo)
	eventHub := &mocks.MockEventHub{}

	registrar := services.NewHubRegisterService(store, eventHub, 30000)
	registrar.RegisterBridge(bridgeInfoes)

	appConfig := store.AppConfig()
	config, err := appConfig.GetDeviceConfig("0x0000000000000013")
	if err != nil {
		t.Fatalf("error loading device config %s", err.Error())
	}

	if config.DebounceOverrides == nil {
		config.DebounceOverrides = make(map[string]*utils.TimeInterval)
	}
	config.DebounceOverrides["illuminance"] = utils.IntervalFromMilliseconds(500)
	// This regression isolates live routing from metrics sampling. Explicit zero
	// keeps every-change observation semantics; significance has separate replays.
	config.ReportingThresholds = map[string]float64{"illuminance": 0, "target_distance": 0}
	appConfig.SetDeviceConfigOverrides(config)

	wg := &sync.WaitGroup{}

	presenceDeviceName := "Test Presence Sensor"

	testCases := []struct {
		deviceName string
		key        string
		value      any
		broadcast  bool
	}{
		{deviceName: presenceDeviceName, key: "target_distance", value: 13.4, broadcast: true},
		{deviceName: presenceDeviceName, key: "target_distance", value: 12.1, broadcast: true}, // live diagnostics bypass sampling
		{deviceName: presenceDeviceName, key: "target_distance", value: 16.3, broadcast: true}, // live diagnostics bypass sampling
		{deviceName: presenceDeviceName, key: "target_distance", value: 20.3, broadcast: true}, // live diagnostics bypass sampling

		{deviceName: presenceDeviceName, key: "presence", value: true, broadcast: true},
		{deviceName: presenceDeviceName, key: "presence", value: true, broadcast: false},
		{deviceName: presenceDeviceName, key: "presence", value: false, broadcast: true},
		{deviceName: presenceDeviceName, key: "presence", value: false, broadcast: false},
		{deviceName: presenceDeviceName, key: "illuminance", value: 10, broadcast: true},
		{deviceName: presenceDeviceName, key: "illuminance", value: 143, broadcast: true}, // live measurements bypass sampling
		{deviceName: presenceDeviceName, key: "illuminance", value: 142, broadcast: true}, // live measurements bypass sampling
		{deviceName: presenceDeviceName, key: "illuminance", value: 129, broadcast: true},
		{deviceName: presenceDeviceName, key: "presence", value: false, broadcast: false},
		{deviceName: presenceDeviceName, key: "presence", value: true, broadcast: true},
		{deviceName: presenceDeviceName, key: "illuminance", value: 321, broadcast: true},
		{deviceName: presenceDeviceName, key: "radar_sensitivity", value: 5, broadcast: true},
		{deviceName: presenceDeviceName, key: "radar_sensitivity", value: 5, broadcast: true},
		{deviceName: presenceDeviceName, key: "illuminance", value: 22, broadcast: true},
		{deviceName: presenceDeviceName, key: "illuminance", value: 21, broadcast: true},
	}

	broadcastHandler := func(eventName string, data interface{}) error {

		wg.Done()
		return nil
	}

	mqtt := &mocks.MockMqttClient{}
	eventHub.SetMockBroadcastEvent(broadcastHandler)

	controllers.RegisterHubController(eventHub, store, mqtt)

	for _, testCase := range testCases {

		lastSeen := time.Now().Format(time.RFC3339)
		payload := map[string]interface{}{}
		if device, err := store.FindDeviceByFriendlyName(testCase.deviceName); err == nil {
			if expose, ok := device.GetExpose(testCase.key); ok && testCase.key == "radar_sensitivity" {
				expose.Data.ExpectReportUntil(time.Now().Add(5 * time.Second))
			}
		}
		payload[testCase.key] = testCase.value
		payload["last_seen"] = lastSeen

		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("failed to marshal payload %v", err)
		}

		if testCase.broadcast {
			wg.Add(1)
		}

		mqtt.Publish(testCase.deviceName, []byte(payloadBytes))

		time.Sleep(200 * time.Millisecond)
		wg.Wait()

	}
}

func waitAvailabilitySignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("availability broadcast timed out")
	}
}

func findAvailabilityTestDevice(t *testing.T, appStore store.AppStore, id string) *devices.Device {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for {
		if device, err := appStore.FindDeviceById(id); err == nil {
			return device
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatal("device registration timed out")
			return nil
		}
	}
}

func TestAvailabilityStatusIsUpdated(t *testing.T) {

	name := "device 1"
	store := utils_test.CreateStore()

	eventHub := mocks.NewMockEventHub()
	offline, online := make(chan struct{}, 2), make(chan struct{}, 2)
	eventHub.SetMockBroadcastEvent(func(name string, payload interface{}) error {
		if name == ws.DeviceUpdated {
			if p, ok := payload.(*devices.UpdatePackage); ok {
				switch p.Availability {
				case devices.OfflineAvailability:
					offline <- struct{}{}
				case devices.OnlineAvailability:
					online <- struct{}{}
				}
			}
		}
		return nil
	})
	mqtt := &mocks.MockMqttClient{}
	hub := controllers.RegisterHubController(eventHub, store, mqtt)
	hub.DeviceAvailabilityTimeoutOverrideInHours = 1

	mqtt.Publish(name, []byte(device1BatterySource))

	id := utils.HashName(name)
	device := findAvailabilityTestDevice(t, store, id)

	if device.GetAvailability() != devices.OnlineAvailability {
		t.Fatalf("want online got offline")
	}

	waitAvailabilitySignal(t, offline)
	if device.GetAvailability() != devices.OfflineAvailability {
		t.Fatalf("want offline got online")
	}

	mqtt.Publish(name, []byte(device1BatterySource))
	waitAvailabilitySignal(t, online)

	id = utils.HashName(name)
	device1, _ := store.FindDeviceById(id)

	if device1.GetAvailability() != devices.OnlineAvailability {
		t.Fatalf("want online got offline")
	}
}

func TestAvailabilityIsDisposed(t *testing.T) {

	name := "device 1"
	store := utils_test.CreateStore()

	eventHub := mocks.NewMockEventHub()
	offline := make(chan struct{}, 2)
	eventHub.SetMockBroadcastEvent(func(name string, payload interface{}) error {
		if name == ws.DeviceUpdated {
			if p, ok := payload.(*devices.UpdatePackage); ok && p.Availability == devices.OfflineAvailability {
				offline <- struct{}{}
			}
		}
		return nil
	})
	mqtt := &mocks.MockMqttClient{}
	hub := controllers.RegisterHubController(eventHub, store, mqtt)
	hub.DeviceAvailabilityTimeoutOverrideInHours = 1

	mqtt.Publish(name, []byte(device1BatterySource))

	id := utils.HashName(name)
	device := findAvailabilityTestDevice(t, store, id)

	if device.GetAvailability() != devices.OnlineAvailability {
		t.Fatalf("want online got offline")
	}

	waitAvailabilitySignal(t, offline)

	if device.GetAvailability() != devices.OfflineAvailability {
		t.Fatalf("want offline got online")
	}
}

func TestHub_DeviceConfigDefaults_DisableDevices(t *testing.T) {

	mqtt := &mocks.MockMqttClient{}
	ws := &mocks.NopWsServer{}

	// setup device
	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	dialDevice := utils_test.CreateDeviceWithExposes("x01111111", "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	lightDevice := utils_test.CreateDeviceWithExposes("x02222222", "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	// setup bridgeInfo List
	devices := []*devices.Device{dialDevice, lightDevice}
	deviceBridgeList := utils_test.CreateBridgeInfoList(devices) // NEED TO FIX, currently i make all devices features which is not right!!!!

	// register hub
	store, cleanup, err := utils_test.CreateFileStore()
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	controllers.RegisterHubController(ws, store, mqtt)

	mqtt.Publish("bridge/devices", deviceBridgeList)
	time.Sleep(100 * time.Millisecond) // give it time to configure bridgeInfo
	//  SETUP END

	payload := map[string]any{"brightness": 10.0, "color_temp": 100}
	mqtt.Publish(lightDevice.FriendlyName, payload)
	time.Sleep(100 * time.Millisecond)

	// // publish dial button device
	payload = map[string]any{"action": "button_2_hold"}
	mqtt.Publish(dialDevice.FriendlyName, payload)
	time.Sleep(100 * time.Millisecond)
	d, _ := store.FindDeviceById("x01111111")
	if d.Exposes["action"].Data.Value() != "button_2_hold" {
		t.Errorf("expected dial device action to be button_2_hold, got %s", d.Exposes["action"].Data.Value())
	}

	appCache := store.AppConfig()
	// create defaults and set devices disabled
	defaults := settings.DefaultDeviceConfig()
	defaults.Disabled = true
	appCache.SetDeviceConfigDefaults(defaults)
	time.Sleep(100 * time.Millisecond)

	payload = map[string]any{"action": "button_1_hold"}
	mqtt.Publish(dialDevice.FriendlyName, payload)
	time.Sleep(100 * time.Millisecond)

	d, _ = store.FindDeviceById("x01111111")
	if d.Exposes["action"].Data.Value() == "button_1_hold" {
		t.Errorf("expected dial device action to be disabled, got %s", d.Exposes["action"].Data.Value())
	}
}

func createMockDialAndLightDevices(dialName string, lightName string) []*devices.Device {

	device1Expose1 := utils_test.CreateEnumEntity("action", utils_test.CreateDialActionEnums())
	device1Expose2 := utils_test.CreateNumericEntity("action_time", 0)
	device1Expose1.Category = bridge.MeasurementCategory
	device1Expose2.Category = bridge.MeasurementCategory

	dialDevice := utils_test.CreateDeviceWithExposes(dialName, "Dial button", []*devices.Entity{device1Expose1, device1Expose2})

	device2Expose1 := utils_test.CreateEntity("brightness", "numeric", nil)
	device2Expose2 := utils_test.CreateEnumEntity("color_temp", utils_test.CreateColorTempPresets())
	device2Expose1.Category = bridge.MeasurementCategory
	device2Expose2.Category = bridge.MeasurementCategory

	lightDevice := utils_test.CreateDeviceWithExposes(lightName, "Attic light", []*devices.Entity{device2Expose1, device2Expose2})

	return []*devices.Device{dialDevice, lightDevice}
}
func TestHubMCPStatusEvents(t *testing.T) {
	t.Run("Status Enabled", func(t *testing.T) {
		mqtt := &mocks.MockMqttClient{}
		eventHub := mocks.NewMockEventHub()
		store := utils_test.CreateStore()

		expectedStatus := mcpserver.MCPStatusInfo{
			Name:             "Test Server",
			Version:          "1.0.0",
			ConnectedClients: 5,
		}

		mockMCP := &mocks.MockMCPStatusProvider{
			MockStatus: func() mcpserver.MCPStatusInfo {
				return expectedStatus
			},
		}

		controllers.RegisterHubController(eventHub, store, mqtt, controllers.WithMCPServer(mockMCP))

		if eventHub.OnLoadMCPEvent == nil {
			t.Fatal("OnLoadMCPStatus handler was not registered")
		}

		result, err := eventHub.OnLoadMCPEvent()
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		status, ok := result.(mcpserver.MCPStatusInfo)
		if !ok {
			t.Fatalf("Expected MCPStatusInfo, got %T", result)
		}

		if status != expectedStatus {
			t.Errorf("Expected status %v, got %v", expectedStatus, status)
		}
	})

	t.Run("Restart Server", func(t *testing.T) {
		mqtt := &mocks.MockMqttClient{}
		eventHub := mocks.NewMockEventHub()
		store := utils_test.CreateStore()

		restartCalled := false
		mockMCP := &mocks.MockMCPStatusProvider{
			MockRestart: func() error {
				restartCalled = true
				return nil
			},
		}
		controllers.RegisterHubController(eventHub, store, mqtt, controllers.WithMCPServer(mockMCP))

		if eventHub.OnRestartMCPEvent == nil {
			t.Fatal("OnRestartMCP handler was not registered")
		}

		_, err := eventHub.OnRestartMCPEvent()
		if err != nil {
			t.Errorf("Unexpected error on restart: %v", err)
		}
		if !restartCalled {
			t.Error("Expected Restart() to be called on MCP server")
		}
	})

	t.Run("Stop Server", func(t *testing.T) {
		mqtt := &mocks.MockMqttClient{}
		eventHub := mocks.NewMockEventHub()
		store := utils_test.CreateStore()

		stopCalled := false
		mockMCP := &mocks.MockMCPStatusProvider{
			MockStop: func() error { stopCalled = true; return nil },
		}

		controllers.RegisterHubController(eventHub, store, mqtt, controllers.WithMCPServer(mockMCP))

		if eventHub.OnStopMCPEvent == nil {
			t.Fatal("OnStopMCP handler was not registered")
		}

		_, err := eventHub.OnStopMCPEvent()
		if err != nil {
			t.Errorf("Unexpected error on stop: %v", err)
		}
		if !stopCalled {
			t.Error("Expected Stop() to be called on MCP server")
		}
	})

	t.Run("Start Server", func(t *testing.T) {
		mqtt := &mocks.MockMqttClient{}
		eventHub := mocks.NewMockEventHub()
		store := utils_test.CreateStore()

		startCalled := false
		mockMCP := &mocks.MockMCPStatusProvider{
			MockStart: func() error { startCalled = true; return nil },
		}

		controllers.RegisterHubController(eventHub, store, mqtt, controllers.WithMCPServer(mockMCP))

		if eventHub.OnStartMCPEvent == nil {
			t.Fatal("OnStartMCP handler was not registered")
		}

		_, err := eventHub.OnStartMCPEvent()
		if err != nil {
			t.Errorf("Unexpected error on start: %v", err)
		}
		if !startCalled {
			t.Error("Expected Start() to be called on MCP server")
		}
	})

}

const (
	replayLightID   = "0x000000000000000e"
	replayLightName = "Test Light 2"
	// The probe is an enum expose (never debounced) absent from the stale/new
	// pair; its broadcast marks that everything delivered before it on the
	// device topic has been handled.
	replayProbe = "power_on_behavior"
)

var replayProbeValues = []string{"off", "on", "previous"}

func newReplayLight() *devices.Device {
	return utils_test.CreateDeviceWithExposes(replayLightID, replayLightName, []*devices.Entity{
		utils_test.CreateEntity("state", "binary", "OFF"),
		utils_test.CreateEntity("brightness", "numeric", 120.0),
		utils_test.CreateEntity("linkquality", "numeric", 0.0),
		utils_test.CreateEnumEntity(replayProbe, map[string]any{"off": "off", "on": "on", "previous": "previous"}),
	})
}

// zigbee2mqttStaleThenNew answers <name>/set like Zigbee2MQTT 2.14.2 (spec F-01):
// first the cached old state with a fresh last_seen and linkquality 0, then the
// new state, back to back. jitter randomises scheduling between the two.
func zigbee2mqttStaleThenNew(h *hubharness.Harness, rng *rand.Rand, state *string) func(topic string, payload []byte) {
	return func(topic string, payload []byte) {
		name, ok := strings.CutSuffix(strings.TrimPrefix(topic, "zigbee2mqtt/"), "/set")
		if !ok {
			return
		}
		var cmd map[string]any
		if err := json.Unmarshal(payload, &cmd); err != nil {
			return
		}
		next, ok := cmd["state"].(string)
		if !ok {
			return
		}
		old := *state
		if strings.EqualFold(next, "TOGGLE") {
			next = map[string]string{"ON": "OFF", "OFF": "ON"}[old]
		}
		*state = next
		lastSeen := time.Now().UTC().Format(time.RFC3339Nano)
		stale, _ := json.Marshal(map[string]any{"state": old, "brightness": 120.0, "linkquality": 0.0, "last_seen": lastSeen})
		fresh, _ := json.Marshal(map[string]any{"state": next, "brightness": 120.0, "linkquality": 87.0, "last_seen": lastSeen})
		h.Paho.Deliver("zigbee2mqtt/"+name, stale)
		for i := rng.Intn(3); i > 0; i-- {
			runtime.Gosched()
		}
		h.Paho.Deliver("zigbee2mqtt/"+name, fresh)
	}
}

type replayOutcome struct {
	trials, wrongFinal, extraBroadcasts, timeouts int
	examples                                      []string
}

func (o *replayOutcome) failed() bool {
	return o.wrongFinal+o.extraBroadcasts+o.timeouts > 0
}

func (o *replayOutcome) note(format string, args ...any) {
	if len(o.examples) < 5 {
		o.examples = append(o.examples, fmt.Sprintf(format, args...))
	}
}

// awaitProbe collects state broadcasts for the light until the probe value
// arrives, so a trial ends only after everything before the probe was handled.
func awaitProbe(updates <-chan *devices.UpdatePackage, probe string) (states []any, ok bool) {
	timeout := time.After(2 * time.Second)
	for {
		select {
		case p := <-updates:
			if s, has := p.Data["state"]; has {
				states = append(states, s)
			}
			if p.Data[replayProbe] == probe {
				return states, true
			}
		case <-timeout:
			return states, false
		}
	}
}

// AC-01, AC-02 (SC-01): the UI toggle path with Zigbee2MQTT's stale-then-new
// reply must end on the new state in arrival order. Spec 007 ADR-005 now forwards
// both writable reports as confirmation evidence; automation still deduplicates state.
func TestReplayStaleThenNewPairEndsOnNewState(t *testing.T) {
	const trials = 2000
	seed := time.Now().UnixNano()
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewSource(seed))

	h := hubharness.New(t, []*devices.Device{newReplayLight()})
	h.Seed(t, map[string]map[string]any{replayLightName: {"state": "OFF", "brightness": 120.0, "linkquality": 87.0}})

	updates := make(chan *devices.UpdatePackage, 64)
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if p, ok := data.(*devices.UpdatePackage); ok && eventName == ws.DeviceUpdated && p.Id == replayLightID {
			updates <- p
		}
	})

	deviceState := "OFF"
	h.Paho.OnPublish(zigbee2mqttStaleThenNew(h, rng, &deviceState))

	out := replayOutcome{}
	for i := 0; i < trials; i++ {
		want := map[string]string{"ON": "OFF", "OFF": "ON"}[deviceState]
		if err := h.EventHub.SetValue(map[string]any{"id": replayLightID, "name": "state", "value": want}); err != nil {
			t.Fatal(err)
		}
		probe := replayProbeValues[i%len(replayProbeValues)]
		h.Deliver(t, replayLightName, map[string]any{replayProbe: probe})

		out.trials++
		states, ok := awaitProbe(updates, probe)
		if !ok {
			out.timeouts++
			out.note("trial %d: probe not observed", i)
			continue
		}
		stored, _ := h.Store.FindDeviceById(replayLightID)
		storedState := stored.Exposes["state"].Data.Value()
		if len(states) == 0 || states[len(states)-1] != want || storedState != want {
			out.wrongFinal++
			out.note("trial %d: want %s, broadcasts %v, stored %v", i, want, states, storedState)
		}
		previous := map[string]string{"ON": "OFF", "OFF": "ON"}[want]
		if len(states) != 2 || states[0] != previous || states[1] != want {
			out.extraBroadcasts++
			out.note("trial %d: want ordered [%s %s], got %v", i, previous, want, states)
		}
	}

	t.Logf("trials=%d wrongFinal=%d extraStateBroadcasts=%d timeouts=%d", out.trials, out.wrongFinal, out.extraBroadcasts, out.timeouts)
	if out.failed() {
		t.Fatalf("stale-then-new replay failed: %d/%d wrong final state, %d with incorrect report sequence, %d timeouts; examples: %v",
			out.wrongFinal, out.trials, out.extraBroadcasts, out.timeouts, out.examples)
	}
}

// Spec 007 ADR-005: identical writable reports both reach live consumers as
// confirmation evidence; final state and automation deduplication stay unchanged.
func TestReplayIdenticalWritablePairPreservesConfirmationReports(t *testing.T) {
	const trials = 500
	h := hubharness.New(t, []*devices.Device{newReplayLight()})
	h.Seed(t, map[string]map[string]any{replayLightName: {"state": "OFF", "brightness": 120.0, "linkquality": 87.0}})

	updates := make(chan *devices.UpdatePackage, 64)
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if p, ok := data.(*devices.UpdatePackage); ok && eventName == ws.DeviceUpdated && p.Id == replayLightID {
			updates <- p
		}
	})

	out := replayOutcome{}
	state := "OFF"
	for i := 0; i < trials; i++ {
		state = map[string]string{"ON": "OFF", "OFF": "ON"}[state]
		h.Deliver(t, replayLightName, map[string]any{"state": state, "linkquality": 87.0})
		h.Deliver(t, replayLightName, map[string]any{"state": state, "linkquality": 87.0})
		probe := replayProbeValues[i%len(replayProbeValues)]
		h.Deliver(t, replayLightName, map[string]any{replayProbe: probe})

		out.trials++
		states, ok := awaitProbe(updates, probe)
		if !ok {
			out.timeouts++
			continue
		}
		stored, _ := h.Store.FindDeviceById(replayLightID)
		if len(states) != 2 || states[0] != state || states[1] != state || stored.Exposes["state"].Data.Value() != state {
			out.wrongFinal++
			out.note("trial %d: want two %s confirmation reports, got %v", i, state, states)
		}
	}
	t.Logf("trials=%d wrong=%d timeouts=%d", out.trials, out.wrongFinal, out.timeouts)
	if out.failed() {
		t.Fatalf("identical pair: %d/%d wrong, %d timeouts; examples: %v", out.wrongFinal, out.trials, out.timeouts, out.examples)
	}
}

// AC-16: with ordered delivery, a bridge handler that subscribes (and waits for
// the SUBACK, which paho completes on its router goroutine) must not stall
// delivery: the subscription completes and the new device's messages flow.
func TestBridgeSubscribeDoesNotStallOrderedDelivery(t *testing.T) {
	light := newReplayLight()
	h := hubharness.New(t, []*devices.Device{light})
	h.Seed(t, map[string]map[string]any{replayLightName: {"state": "OFF"}})

	hall := utils_test.CreateDeviceWithExposes("0xhall", "Hall light", []*devices.Entity{
		utils_test.CreateEntity("state", "binary", "OFF"),
	})
	bridgeList, err := json.Marshal(utils_test.CreateBridgeInfoList([]*devices.Device{light, hall}))
	if err != nil {
		t.Fatal(err)
	}
	h.Paho.Deliver("zigbee2mqtt/bridge/devices", bridgeList)
	h.AwaitKnownTopics(t, bridgeList, 2) // the wildcard handler now accepts the new name
	h.Seed(t, map[string]map[string]any{"Hall light": {"state": "ON"}})
}

// AC-15: HTTP data-collector ingestion uses the same ordered path as MQTT.
func TestHTTPIngestionIsOrderedPerDevice(t *testing.T) {
	const messages = 1000
	h := hubharness.New(t, []*devices.Device{newReplayLight()})
	h.Seed(t, map[string]map[string]any{replayLightName: {"state": "OFF"}})

	updates := make(chan *devices.UpdatePackage, messages+1)
	burstObserved := make(chan struct{})
	stateBroadcasts := 0 // Owned by this device lane; the test waits on burstObserved.
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if p, ok := data.(*devices.UpdatePackage); ok && eventName == ws.DeviceUpdated {
			updates <- p
			if _, isState := p.Data["state"]; isState {
				stateBroadcasts++
				if stateBroadcasts == messages {
					close(burstObserved)
				}
			}
		}
	})

	want := make([]any, 0, messages)
	for i := 0; i < messages; i++ {
		state := [2]string{"ON", "OFF"}[i%2]
		want = append(want, state)
		if err := h.Hub.Enqueue(replayLightName, map[string]interface{}{"state": state}, "http"); err != nil {
			t.Fatal(err)
		}
	}
	// The burst fills the bounded device queue. Its completion probe is an
	// additional task, so acknowledge the burst before submitting that task.
	// Otherwise a valid scheduler can reject only the probe as queue overflow.
	select {
	case <-burstObserved:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP state burst did not drain")
	}
	if err := h.Hub.Enqueue(replayLightName, map[string]interface{}{replayProbe: "on"}, "http"); err != nil {
		t.Fatal(err)
	}

	states, ok := awaitProbe(updates, "on")
	if !ok {
		t.Fatalf("probe not observed; %d state broadcasts", len(states))
	}
	if len(states) != messages {
		t.Fatalf("%d state broadcasts, want %d", len(states), messages)
	}
	for i := range want {
		if states[i] != want[i] {
			t.Fatalf("broadcast %d is %v, want %v", i, states[i], want[i])
		}
	}
}

// Spec 115: the controller uses the injected persistent history store and a replacement
// controller restores its records after the store is reopened.
func TestHubControllerRestoresPersistedAutomationHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	store, err := automations.OpenRunHistoryStoreAt(path)
	require.NoError(t, err)
	eventHub := mocks.NewMockEventHub()
	eventHub.SetMockBroadcastEvent(func(string, interface{}) error { return nil })
	hub := controllers.RegisterHubController(eventHub, utils_test.CreateStore(), &mocks.MockMqttClient{},
		controllers.WithAutomationHistoryStore(store))
	require.NotNil(t, hub.AutomationHistoryStore())
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	hub.AutomationHistory().Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", At: base,
		Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeFailure, Error: "publish failed",
	})
	require.NoError(t, hub.AutomationHistory().Close())

	reopenedStore, err := automations.OpenRunHistoryStoreAt(path)
	require.NoError(t, err)
	reopenedHub := controllers.RegisterHubController(mocks.NewMockEventHub(), utils_test.CreateStore(), &mocks.MockMqttClient{},
		controllers.WithAutomationHistoryStore(reopenedStore))
	require.NotNil(t, reopenedHub.AutomationHistoryStore())
	records := reopenedHub.AutomationHistory().List("a")
	require.Len(t, records, 1)
	require.Equal(t, automations.AutomationOutcomeFailure, records[0].Outcome)
	require.Equal(t, "publish failed", records[0].Error)
	require.NoError(t, reopenedHub.AutomationHistory().Close())
}

// Spec 117: clearing all history persists the reset and broadcasts new generations.
func TestHubControllerClearAllAutomationHistoryBroadcasts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	store, err := automations.OpenRunHistoryStoreAt(path)
	require.NoError(t, err)
	eventHub := mocks.NewMockEventHub()
	var broadcastEvent string
	var broadcastPayload interface{}
	eventHub.SetMockBroadcastEvent(func(name string, payload interface{}) error {
		broadcastEvent, broadcastPayload = name, payload
		return nil
	})
	hub := controllers.RegisterHubController(eventHub, utils_test.CreateStore(), &mocks.MockMqttClient{},
		controllers.WithAutomationHistoryStore(store))
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	hub.AutomationHistory().Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", At: base,
		Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeFailure, Error: "failed",
	})
	hub.AutomationHistory().Record(automations.AutomationRun{
		AutomationID: "b", TriggerName: "action", At: base,
		Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	result, err := hub.ClearAllAutomationHistory()
	require.NoError(t, err)
	require.Equal(t, 2, result.Runs)
	require.Equal(t, 2, result.Automations)
	require.GreaterOrEqual(t, result.ClearedThrough, uint64(1))
	require.Equal(t, ws.AutomationHistoryCleared, broadcastEvent)
	cleared, ok := broadcastPayload.(automations.AutomationHistoryClearResult)
	require.True(t, ok)
	require.Equal(t, result, cleared)
	require.Len(t, hub.AutomationHistory().List("a"), 0)
	require.NoError(t, hub.AutomationHistory().Close())
}

// AC-14: when the hub context ends, the lanes stop taking work.
func TestHubStopsIngestingWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	hub := controllers.RegisterHubController(&mocks.NopWsServer{}, utils_test.CreateStore(), &mocks.MockMqttClient{}, controllers.WithContext(ctx))
	cancel()

	deadline := time.Now().Add(hubharness.Timeout)
	for time.Now().Before(deadline) {
		if err := hub.Enqueue("some device", map[string]interface{}{"state": "ON"}, "http"); err != nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("hub still accepted messages after its context ended")
}

const (
	atticID   = "0x000000000000000e"
	atticName = "Test Light 2"
)

var atticBridge = []byte(`[
 {"ieee_address":"` + atticID + `","friendly_name":"` + atticName + `","type":"Router","interview_completed":true,
  "definition":{"exposes":[{"type":"light","features":[
   {"type":"binary","name":"state","property":"state","access":7,"value_on":"ON","value_off":"OFF","value_toggle":"TOGGLE"}]},
   {"type":"enum","name":"` + replayProbe + `","property":"` + replayProbe + `","access":7,"values":["off","on","previous"]}]}}
]`)

// atticAutomation is the synthetic 0x000000000000000e recipe (unconditional manual
// "state" trigger) with its schedules removed and enabled as given.
func atticAutomation(t *testing.T, enabled bool) automations.Automation {
	t.Helper()
	automation := hubharness.LoadAutomationConfig(t, atticID)
	device := automation.(*automations.Device)
	device.Schedules = nil
	device.Enabled = enabled
	return device
}

type publishLog struct {
	mu       sync.Mutex
	commands []string
}

func (p *publishLog) record(topic string, payload []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.commands = append(p.commands, topic+" "+string(payload))
}

func (p *publishLog) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.commands...)
}

// AC-10: errors from the engine reach the caller unchanged.
func TestTriggerManualKeepsEngineErrors(t *testing.T) {
	h := hubharness.NewFromBridge(t, atticBridge, 1, atticAutomation(t, false))
	h.Seed(t, map[string]map[string]any{atticName: {"state": "OFF"}})

	cases := []struct {
		name, automationID, trigger, want string
	}{
		{"unknown automation", "0xunknown", "state", "automation 0xunknown is not ready"},
		{"disabled automation", atticID, "state", "automation is disabled"},
	}
	for _, c := range cases {
		err := h.Hub.TriggerManual(context.Background(), c.automationID, c.trigger)
		if err == nil || err.Error() != c.want || errors.Is(err, automationmodels.ErrLaneBusy) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}

	enabled := hubharness.NewFromBridge(t, atticBridge, 1, atticAutomation(t, true))
	enabled.Seed(t, map[string]map[string]any{atticName: {"state": "OFF"}})
	err := enabled.Hub.TriggerManual(context.Background(), atticID, "nope")
	if err == nil || err.Error() != "trigger nope not found" {
		t.Errorf("unknown trigger: got %v", err)
	}
}

// AC-08, AC-10, FR-04: a manual trigger runs on its device lane; if the lane
// does not start it before the deadline it fails with ErrLaneBusy and never runs.
func TestTriggerManualRunsOnDeviceLane(t *testing.T) {
	h := hubharness.NewFromBridge(t, atticBridge, 1, atticAutomation(t, true))
	h.Seed(t, map[string]map[string]any{atticName: {"state": "OFF"}})
	published := &publishLog{}
	h.Paho.OnPublish(published.record)

	if err := h.Hub.TriggerManual(context.Background(), atticID, "state"); err != nil {
		t.Fatalf("idle lane: %v", err)
	}
	if got := published.all(); len(got) != 1 || got[0] != "zigbee2mqtt/"+atticName+"/set {\"state\":\"TOGGLE\"}" {
		t.Fatalf("published %v, want one TOGGLE", got)
	}

	// Hold the device lane inside a broadcast for this device.
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if p, ok := data.(*devices.UpdatePackage); ok && p.Data[replayProbe] == "on" {
			once.Do(func() { close(entered); <-release })
		}
	})
	h.Deliver(t, atticName, map[string]any{replayProbe: "on"})
	<-entered

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := h.Hub.TriggerManual(ctx, atticID, "state")
	if !errors.Is(err, automationmodels.ErrLaneBusy) {
		t.Fatalf("busy lane: got %v, want ErrLaneBusy", err)
	}
	close(release)

	// Drain the lane, then confirm the abandoned trigger never published.
	probed := make(chan struct{})
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if p, ok := data.(*devices.UpdatePackage); ok && p.Data[replayProbe] == "off" {
			close(probed)
		}
	})
	h.Deliver(t, atticName, map[string]any{replayProbe: "off"})
	select {
	case <-probed:
	case <-time.After(hubharness.Timeout):
		t.Fatal("lane did not drain")
	}
	if got := published.all(); len(got) != 1 {
		t.Fatalf("abandoned trigger published: %v", got)
	}
}

// FR-06 regression: first messages for many new devices arriving concurrently
// from MQTT and HTTP. Before spec 005 this crashed the process with
// "concurrent map read and map write" on responseHandlers (see plan T003).
func TestConcurrentFirstMessagesFromMQTTAndHTTP(t *testing.T) {
	const count = 20
	devs := make([]*devices.Device, count)
	for i := range devs {
		devs[i] = utils_test.CreateDeviceWithExposes(fmt.Sprintf("0xfirst%02d", i), fmt.Sprintf("first device %02d", i), []*devices.Entity{
			utils_test.CreateEntity("state", "binary", "OFF"),
		})
	}
	h := hubharness.New(t, devs)

	added := make(chan string, count)
	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		if eventName == ws.DeviceAdded {
			added <- data.(*devices.Device).FriendlyName
		}
	})

	var wg sync.WaitGroup
	for i, dev := range devs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				h.Deliver(t, dev.FriendlyName, map[string]any{"state": "ON"})
				return
			}
			if err := h.Hub.Enqueue(dev.FriendlyName, map[string]interface{}{"state": "ON"}, "http"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	seen := map[string]bool{}
	timeout := time.After(hubharness.Timeout)
	for len(seen) < count {
		select {
		case name := <-added:
			seen[name] = true
		case <-timeout:
			t.Fatalf("%d of %d devices created", len(seen), count)
		}
	}
}

const (
	benchDevices  = 20
	benchMessages = 1000
)

// BenchmarkMixedBurst (NFR-01, NFR-02) measures one 1,000-message burst spread
// over 20 devices through the production path (paho callback → hub → processor
// → Update → broadcast). Every message carries a distinct event action, so each
// produces exactly one deviceUpdated broadcast; state and linkquality vary so
// dedupe and debounce paths are exercised too. Reported metrics:
// p50/p95-ns (per-message latency from delivery to broadcast), allocs/op (per
// burst), idle-goroutines (goroutines owned by this hub once the run settles)
// and goroutine-growth (versus before the first burst).
func BenchmarkMixedBurst(b *testing.B) {
	devs := make([]*devices.Device, benchDevices)
	seed := make(map[string]map[string]any, benchDevices)
	for i := range devs {
		name := fmt.Sprintf("bench device %02d", i)
		devs[i] = utils_test.CreateDeviceWithExposes(fmt.Sprintf("0xbench%02d", i), name, []*devices.Entity{
			utils_test.CreateEnumEntity("action", map[string]any{}),
			utils_test.CreateEntity("state", "binary", "OFF"),
			utils_test.CreateEntity("linkquality", "numeric", 0.0),
		})
		seed[name] = map[string]any{"state": "OFF", "linkquality": 1.0}
	}

	start := settle(b)
	h := hubharness.New(b, devs)
	h.Seed(b, seed)

	total := b.N * benchMessages
	sentAt := make([]time.Time, total)
	latency := make([]time.Duration, total)
	var handled atomic.Int64
	done := make(chan struct{}, 1)
	var target atomic.Int64

	h.EventHub.OnBroadcast(func(eventName string, data interface{}) {
		p, ok := data.(*devices.UpdatePackage)
		if !ok || eventName != ws.DeviceUpdated {
			return
		}
		action, _ := p.Data["action"].(string)
		seq, found := strings.CutPrefix(action, "bench_")
		if !found {
			return
		}
		n, _ := strconv.Atoi(seq)
		latency[n] = time.Since(sentAt[n])
		if handled.Add(1) == target.Load() {
			done <- struct{}{}
		}
	})

	settle(b)
	before := runtime.NumGoroutine()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		target.Store(int64((i + 1) * benchMessages))
		for k := 0; k < benchMessages; k++ {
			n := i*benchMessages + k
			dev := devs[k%benchDevices]
			payload := []byte(fmt.Sprintf(`{"action":"bench_%d","state":"%s","linkquality":%d}`,
				n, [2]string{"ON", "OFF"}[(k/benchDevices)%2], k%255))
			sentAt[n] = time.Now()
			h.Paho.Deliver("zigbee2mqtt/"+dev.FriendlyName, payload)
		}
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			b.Fatalf("burst %d: handled %d of %d", i, handled.Load(), target.Load())
		}
	}
	b.StopTimer()

	idle := settle(b)
	slices.Sort(latency)
	b.ReportMetric(float64(latency[total/2].Nanoseconds()), "p50-ns")
	b.ReportMetric(float64(latency[total*95/100].Nanoseconds()), "p95-ns")
	b.ReportMetric(float64(idle-start), "idle-goroutines")
	b.ReportMetric(float64(idle-before), "goroutine-growth")
}

// settle waits until the goroutine count stops changing, then returns it.
func settle(tb testing.TB) int {
	tb.Helper()
	last, stable := runtime.NumGoroutine(), 0
	deadline := time.Now().Add(5 * time.Second)
	for stable < 5 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		if n := runtime.NumGoroutine(); n == last {
			stable++
		} else {
			last, stable = n, 0
		}
	}
	return last
}

func TestConfigurationConfirmationUsesConfiguredTimeout(t *testing.T) {
	device := devices.NewDevice("config-sensor")
	device.FriendlyName = "config-sensor"
	field := devices.NewEntity("new_config_property")
	field.Type, field.AccessMode, field.Category = bridge.NumericDataType, bridge.ReadWriteAccessMode, bridge.ConfigCategory
	field.Data.SetValue(float64(6))
	device.Exposes[field.Name] = field
	h := hubharness.New(t, []*devices.Device{device})
	h.Seed(t, map[string]map[string]any{device.FriendlyName: {field.Name: float64(6)}})
	cfg := settings.NewDeviceConfig(device.Id)
	timeout := 60000
	cfg.CommandConfirmationTimeoutMs = &timeout
	if err := h.Store.AppConfig().SetDeviceConfigOverrides(cfg); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	if err := h.EventHub.SetValue(map[string]any{"id": device.Id, "name": field.Name, "value": float64(6)}); err != nil {
		t.Fatal(err)
	}
	stored, err := h.Store.FindDeviceById(device.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Exposes[field.Name].Data.ConsumeExpectedReport(before.Add(10 * time.Second)) {
		t.Fatal("request ignored configured confirmation window")
	}
	if stored.Exposes[field.Name].Data.Value() != float64(6) {
		t.Fatal("request optimistically changed device state")
	}
	if err := h.EventHub.SetValue(map[string]any{"id": device.Id, "name": "missing", "value": float64(6)}); err == nil {
		t.Fatal("unknown command field accepted")
	}
}

func TestDerivedPresenceDeviceFollowsFrames(t *testing.T) {
	h := hubharness.NewFromBridge(t, []byte(`[]`), 0)
	source := devices.NewDevice("spatial-source")
	source.Provider = "esphome"
	source.ConnectionType = "esphome"
	source.FriendlyName = "Hall radar"
	source.PowerSource = "mains"
	source.SetAvailability(devices.OnlineAvailability)
	for _, entity := range []*devices.Entity{
		presenceEntity("target_x", bridge.NumericDataType, "mm"),
		presenceEntity("target_y", bridge.NumericDataType, "mm"),
		presenceEntity("target_active", bridge.BinaryDataType, ""),
	} {
		source.Exposes[entity.Name] = entity
	}

	cfg := settings.NewDeviceConfig(source.Id)
	cfg.Spatial = &settings.SpatialConfig{
		Scale:    6000,
		Mappings: []settings.SpatialMapping{{X: "target_x", Y: "target_y", Active: "target_active"}},
		Workspace: &settings.SpatialWorkspace{
			Version: 1,
			Zones: []settings.SpatialZone{{
				ID: "desk", Name: "Desk", Kind: "detection", Shape: "rectangle",
				Points: []settings.SpatialPoint{{X: 0, Y: 1000}, {X: 1000, Y: 1000}, {X: 1000, Y: 2000}, {X: 0, Y: 2000}},
			}},
		},
	}
	require.NoError(t, h.Store.AppConfig().SetDeviceConfigOverrides(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, h.Hub.RegisterProviderDevice(ctx, source))
	defer func() { _ = h.Hub.RemoveProviderDevice(context.Background(), source.Id) }()

	derivedID := spatial.DeviceID(source.Id)
	// Removing the mapping must also broadcast a device list without the derived device, so an
	// open browser drops it instead of keeping stale presence rows.
	var listMu sync.Mutex
	listWithoutDerived := false
	var seenEvents []string
	h.EventHub.OnBroadcast(func(event string, data interface{}) {
		listMu.Lock()
		seenEvents = append(seenEvents, event)
		listMu.Unlock()
		if event != ws.DeviceList {
			return
		}
		list, ok := data.([]*devices.Device)
		if !ok {
			return
		}
		for _, device := range list {
			if device.Id == derivedID {
				return
			}
		}
		listMu.Lock()
		listWithoutDerived = true
		listMu.Unlock()
	})
	require.Eventually(t, func() bool {
		device, err := h.Store.FindDeviceById(derivedID)
		return err == nil && device != nil
	}, 5*time.Second, 50*time.Millisecond, "derived device was never registered")

	// Frames are change-driven and rate-limited to 100 ms, so reports must be spaced like a
	// real sensor (4 Hz) for the engine to see consecutive samples.
	for _, point := range []struct{ x, y float64 }{{500, 1500}, {520, 1550}, {540, 1600}} {
		require.NoError(t, h.Hub.UpdateProviderDevice(ctx, source.Id, map[string]interface{}{
			"target_x": point.x, "target_y": point.y, "target_active": true,
		}))
		time.Sleep(150 * time.Millisecond)
	}

	occupied, _, _ := spatial.ZoneEntityNames("desk")
	require.Eventually(t, func() bool {
		device, err := h.Store.FindDeviceById(derivedID)
		if err != nil || device == nil {
			return false
		}
		entity, ok := device.GetExpose(occupied)
		return ok && entity.Data.Value() == true
	}, 5*time.Second, 100*time.Millisecond, "derived zone occupancy never turned true")

	// Removing the whole mapping retires the derived device instead of freezing its values.
	require.NoError(t, h.Store.AppConfig().SetDeviceConfigOverrides(settings.NewDeviceConfig(source.Id)))
	require.Eventually(t, func() bool {
		device, err := h.Store.FindDeviceById(derivedID)
		return err != nil || device == nil
	}, 5*time.Second, 100*time.Millisecond, "derived device survived mapping removal")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !listWithoutDerived {
		time.Sleep(50 * time.Millisecond)
		listMu.Lock()
		ready := listWithoutDerived
		listMu.Unlock()
		if ready {
			break
		}
	}
	listMu.Lock()
	ready, events := listWithoutDerived, append([]string(nil), seenEvents...)
	listMu.Unlock()
	if !ready {
		t.Fatalf("removal did not broadcast a fresh device list; events=%v", events)
	}
}

func presenceEntity(name string, dataType bridge.ExposeDataType, unit string) *devices.Entity {
	entity := devices.NewEntity(name)
	entity.Type = dataType
	entity.Unit = unit
	entity.AccessMode = bridge.ReadAccessMode
	entity.Category = bridge.MeasurementCategory
	return entity
}

// The settings save is one path: persist both values, apply the timezone to the
// scheduler immediately, and leave the previous values active on validation failure.
func TestSaveHubSettingsPersistsAndAppliesTimezone(t *testing.T) {
	h := hubharness.New(t, []*devices.Device{newReplayLight()})
	t.Cleanup(func() { automations.SetScheduleTimezone("") })

	result, err := h.EventHub.SaveHubSettings(map[string]any{
		"timezone":  "America/New_York",
		"baseTopic": "home/zigbee",
	})
	require.NoError(t, err)
	config, ok := result.(*settings.AppConfig)
	require.True(t, ok)
	require.Equal(t, "America/New_York", config.Hub.Timezone)
	require.Equal(t, "home/zigbee", config.MQTT.BaseTopic)
	require.Equal(t, "America/New_York", h.Store.AppConfig().HubTimezone())
	require.Equal(t, "home/zigbee", h.Store.AppConfig().MQTTBaseTopic())
	require.Equal(t, "America/New_York", automations.ScheduleLocation().String())

	_, err = h.EventHub.SaveHubSettings(map[string]any{
		"timezone":  "Not/AZone",
		"baseTopic": "home/zigbee",
	})
	require.Error(t, err)
	require.Equal(t, "America/New_York", h.Store.AppConfig().HubTimezone())
	require.Equal(t, "home/zigbee", h.Store.AppConfig().MQTTBaseTopic())
}

type failingConnectMqtt struct {
	mocks.MockMqttClient
}

func (f *failingConnectMqtt) Connect() error {
	return errors.New("broker unavailable")
}

// Spec 115/120: a connect failure must join the run-history worker and release
// its database instead of leaking both behind a discarded controller.
func TestHubControllerConnectFailureClosesHistoryWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	store, err := automations.OpenRunHistoryStoreAt(path)
	require.NoError(t, err)
	hub := controllers.RegisterHubController(mocks.NewMockEventHub(), utils_test.CreateStore(), &failingConnectMqtt{},
		controllers.WithAutomationHistoryStore(store))
	require.Nil(t, hub)
	reopened, err := automations.OpenRunHistoryStoreAt(path)
	require.NoError(t, err)
	require.NoError(t, reopened.Close())
}

// Spec 133: Zigbee2MQTT availability is liveness-only. It reaches the device lane,
// broadcasts/persists availability + last_seen, leaves exposes untouched, and normal
// state reports plus automation triggers still work afterwards.
func TestBridgeAvailabilityUpdatesLivenessWithoutTouchingState(t *testing.T) {
	state := utils_test.CreateEntity("state", "enum", "OFF")
	device := utils_test.CreateDeviceWithExposes("0xbridgedoor", "Front door sensor", []*devices.Entity{state})
	device.PowerSource = "battery"
	h := hubharness.New(t, []*devices.Device{device})
	updates := make(chan *devices.UpdatePackage, 16)
	h.EventHub.OnBroadcast(func(event string, data interface{}) {
		if event != ws.DeviceUpdated {
			return
		}
		if p, ok := data.(*devices.UpdatePackage); ok && p.Id == device.Id {
			updates <- p
		}
	})
	nextUpdate := func(action string) *devices.UpdatePackage {
		t.Helper()
		select {
		case p := <-updates:
			return p
		case <-time.After(hubharness.Timeout):
			t.Fatalf("timed out waiting for deviceUpdated after %s", action)
			return nil
		}
	}
	waitStored := func(action string, check func(*devices.Device) bool) *devices.Device {
		t.Helper()
		deadline := time.Now().Add(hubharness.Timeout)
		for {
			stored, err := h.Store.FindDeviceById(device.Id)
			if err == nil && stored != nil && check(stored) {
				return stored
			}
			if time.Now().After(deadline) {
				t.Fatalf("stored device did not reflect %s: device=%+v err=%v", action, stored, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// First-ever availability arrives before any state report for this placeholder.
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"online"}`))
	online := nextUpdate("bridge online")
	require.Equal(t, devices.OnlineAvailability, online.Availability)
	require.NotEmpty(t, online.LastSeen)
	require.Empty(t, online.Data)
	stored := waitStored("bridge online", func(d *devices.Device) bool {
		return d.GetAvailability() == devices.OnlineAvailability && d.GetLastSeen() == online.LastSeen
	})
	expose, ok := stored.GetExpose("state")
	require.True(t, ok)
	require.Nil(t, expose.Data.Value(), "availability must not write an expose named state")

	// A real state report still travels the normal path after availability-only startup.
	h.Deliver(t, "Front door sensor", map[string]any{"state": "ON", "last_seen": "2026-12-20T12:34:56Z"})
	live := nextUpdate("state report")
	require.Equal(t, "ON", live.Data["state"])
	stored = waitStored("state report", func(d *devices.Device) bool {
		e, ok := d.GetExpose("state")
		return ok && e.Data.Value() == "ON"
	})
	require.Equal(t, "2026-12-20T12:34:56Z", stored.GetLastSeen())

	// Bridge offline takes the device offline without losing values or last_seen.
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"offline"}`))
	offline := nextUpdate("bridge offline")
	require.Equal(t, devices.OfflineAvailability, offline.Availability)
	require.Equal(t, "2026-12-20T12:34:56Z", offline.LastSeen)
	require.Empty(t, offline.Data)
	stored = waitStored("bridge offline", func(d *devices.Device) bool {
		return d.GetAvailability() == devices.OfflineAvailability
	})
	expose, ok = stored.GetExpose("state")
	require.True(t, ok)
	require.Equal(t, "ON", expose.Data.Value())
	require.Equal(t, "2026-12-20T12:34:56Z", stored.GetLastSeen())

	// Duplicate offline and malformed payloads emit nothing; the next valid online frame
	// is the next observed update, proving the rejected frames had no effect.
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"offline"}`))
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"sleeping"}`))
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{`))
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"online"}`))
	revived := nextUpdate("bridge online after rejected frames")
	require.Equal(t, devices.OnlineAvailability, revived.Availability)
	require.NotEmpty(t, revived.LastSeen)
	require.Empty(t, revived.Data)
	stored = waitStored("bridge online after rejected frames", func(d *devices.Device) bool {
		return d.GetAvailability() == devices.OnlineAvailability && d.GetLastSeen() == revived.LastSeen
	})
	expose, ok = stored.GetExpose("state")
	require.True(t, ok)
	require.Equal(t, "ON", expose.Data.Value())

	// Unknown device availability is dropped at MQTT authority; the valid offline frame
	// for the known device is the next update and no Ghost device was created.
	h.Paho.Deliver("zigbee2mqtt/Ghost sensor/availability", []byte(`{"state":"online"}`))
	h.Paho.Deliver("zigbee2mqtt/Front door sensor/availability", []byte(`{"state":"offline"}`))
	barrier := nextUpdate("barrier offline")
	require.Equal(t, devices.OfflineAvailability, barrier.Availability)
	_, err := h.Store.FindDeviceByFriendlyName("Ghost sensor")
	require.Error(t, err, "availability must never create a device")
	require.Error(t, h.Hub.IngestDeviceAvailability("", []byte(`{"state":"online"}`)))
}

type recordingDeviceAlertObserver struct {
	mu           sync.Mutex
	observations []notify.DeviceObservation
	forgets      []string
	resets       int
}

func (o *recordingDeviceAlertObserver) Observe(obs notify.DeviceObservation) {
	o.mu.Lock()
	o.observations = append(o.observations, obs)
	o.mu.Unlock()
}

func (o *recordingDeviceAlertObserver) Forget(id string) {
	o.mu.Lock()
	o.forgets = append(o.forgets, id)
	o.mu.Unlock()
}

func (o *recordingDeviceAlertObserver) Reset() {
	o.mu.Lock()
	o.resets++
	o.mu.Unlock()
}

func (o *recordingDeviceAlertObserver) latest(id string) (notify.DeviceObservation, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i := len(o.observations) - 1; i >= 0; i-- {
		if o.observations[i].ID == id {
			return o.observations[i], true
		}
	}
	return notify.DeviceObservation{}, false
}

func (o *recordingDeviceAlertObserver) forgot(id string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, got := range o.forgets {
		if got == id {
			return true
		}
	}
	return false
}

func TestControllerWiresAcceptedStateAvailabilityDisableAndRemovalToAlertObserver(t *testing.T) {
	battery := utils_test.CreateEntity("battery", "numeric", float64(80))
	device := utils_test.CreateDeviceWithExposes("0xalertbatt", "Battery Sensor", []*devices.Entity{battery})
	device.PowerSource = "battery"
	bridgeList, err := json.Marshal(utils_test.CreateBridgeInfoList([]*devices.Device{device}))
	require.NoError(t, err)
	transport := mocks.NewMockEventHub()
	transport.SetMockBroadcastEvent(func(string, interface{}) error { return nil })
	observer := &recordingDeviceAlertObserver{}
	h := hubharness.NewFromBridgeWithEventHub(t, bridgeList, 1, transport,
		controllers.WithDeviceAlertObserver(observer))

	// Seed establishes an online/battery baseline.
	h.Seed(t, map[string]map[string]any{"Battery Sensor": {"battery": float64(80)}})
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(device.Id)
		return ok && obs.Availability == devices.OnlineAvailability && obs.BatteryPercent != nil && *obs.BatteryPercent == 80
	}, hubharness.Timeout, 5*time.Millisecond)

	// Accepted battery state is observed with the new value.
	h.Deliver(t, "Battery Sensor", map[string]any{"battery": float64(19)})
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(device.Id)
		return ok && obs.BatteryPercent != nil && *obs.BatteryPercent == 19
	}, hubharness.Timeout, 5*time.Millisecond)

	// Broker availability transitions reach the observer with the device name.
	h.Paho.Deliver("zigbee2mqtt/Battery Sensor/availability", []byte(`{"state":"offline"}`))
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(device.Id)
		return ok && obs.Availability == devices.OfflineAvailability && obs.Name == "Battery Sensor"
	}, hubharness.Timeout, 5*time.Millisecond)
	h.Paho.Deliver("zigbee2mqtt/Battery Sensor/availability", []byte(`{"state":"online"}`))
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(device.Id)
		return ok && obs.Availability == devices.OnlineAvailability
	}, hubharness.Timeout, 5*time.Millisecond)

	// Disabling the device forgets its memory-only alert state.
	disabled := settings.NewDeviceConfig(device.Id)
	disabled.Disabled = true
	require.NoError(t, h.Store.AppConfig().SetDeviceConfigOverrides(disabled))
	require.Eventually(t, func() bool { return observer.forgot(device.Id) }, hubharness.Timeout, 5*time.Millisecond)

	// Provider devices use the same state/availability hooks, and removal forgets state.
	provider := devices.NewDevice("provider-alert")
	provider.Provider = "esphome"
	provider.FriendlyName = "Provider Alert"
	providerBattery := utils_test.CreateEntity("battery", "numeric", float64(70))
	provider.Exposes[providerBattery.Name] = providerBattery
	ctx, cancel := context.WithTimeout(context.Background(), hubharness.Timeout)
	defer cancel()
	require.NoError(t, h.Hub.RegisterProviderDevice(ctx, provider))
	require.Eventually(t, func() bool {
		_, ok := observer.latest(provider.Id)
		return ok
	}, hubharness.Timeout, 5*time.Millisecond)
	require.NoError(t, h.Hub.UpdateProviderDevice(ctx, provider.Id, map[string]interface{}{"battery": float64(19)}))
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(provider.Id)
		return ok && obs.BatteryPercent != nil && *obs.BatteryPercent == 19
	}, hubharness.Timeout, 5*time.Millisecond)
	require.NoError(t, h.Hub.ProviderDeviceOffline(ctx, provider.Id))
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(provider.Id)
		return ok && obs.Availability == devices.OfflineAvailability
	}, hubharness.Timeout, 5*time.Millisecond)
	require.NoError(t, h.Hub.RemoveProviderDevice(ctx, provider.Id))
	require.Eventually(t, func() bool { return observer.forgot(provider.Id) }, hubharness.Timeout, 5*time.Millisecond)
}

func TestControllerWiresLocalTimeoutAndProviderOfflineFallbackToAlertObserver(t *testing.T) {
	// Local last_seen timeout: zero-hour override makes the existing monitor expire
	// the seeded online device after its next tick.
	state := utils_test.CreateEntity("state", "enum", "ON")
	device := utils_test.CreateDeviceWithExposes("0xlocaltimeout", "Local Timeout Sensor", []*devices.Entity{state})
	bridgeList, err := json.Marshal(utils_test.CreateBridgeInfoList([]*devices.Device{device}))
	require.NoError(t, err)
	transport := mocks.NewMockEventHub()
	transport.SetMockBroadcastEvent(func(string, interface{}) error { return nil })
	observer := &recordingDeviceAlertObserver{}
	h := hubharness.NewFromBridgeWithEventHub(t, bridgeList, 1, transport, controllers.WithDeviceAlertObserver(observer))
	h.Hub.DeviceAvailabilityTimeoutOverrideInHours = 0
	old := time.Now().Add(-time.Hour).Format(time.RFC3339)
	h.Seed(t, map[string]map[string]any{
		"Local Timeout Sensor": {"state": "ON", "last_seen": old},
	})
	require.Eventually(t, func() bool {
		obs, ok := observer.latest(device.Id)
		return ok && obs.Availability == devices.OfflineAvailability
	}, hubharness.Timeout, 20*time.Millisecond)

	// Provider offline fallback with no active lifetime (for example after a hub
	// restart) still feeds the alert observer.
	emptyBridge, err := json.Marshal(utils_test.CreateBridgeInfoList(nil))
	require.NoError(t, err)
	transport = mocks.NewMockEventHub()
	transport.SetMockBroadcastEvent(func(string, interface{}) error { return nil })
	fallbackObserver := &recordingDeviceAlertObserver{}
	fallback := hubharness.NewFromBridgeWithEventHub(t, emptyBridge, 0, transport, controllers.WithDeviceAlertObserver(fallbackObserver))
	provider := devices.NewDevice("stored-provider")
	provider.Provider = "esphome"
	provider.FriendlyName = "Stored Provider"
	provider.SetAvailability(devices.OnlineAvailability)
	require.NoError(t, fallback.Store.StoreDevice(provider.FriendlyName, provider))
	ctx, cancel := context.WithTimeout(context.Background(), hubharness.Timeout)
	defer cancel()
	require.NoError(t, fallback.Hub.ProviderDeviceOffline(ctx, provider.Id))
	require.Eventually(t, func() bool {
		obs, ok := fallbackObserver.latest(provider.Id)
		return ok && obs.Availability == devices.OfflineAvailability && obs.Name == provider.FriendlyName
	}, hubharness.Timeout, 5*time.Millisecond)
}
