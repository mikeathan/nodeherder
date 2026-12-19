package ws_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"node-herder/internal/api"
	"node-herder/internal/automations"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/mqtt"
	"node-herder/internal/ws"
	"node-herder/mocks"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/settings"
	utils_test "node-herder/testing"
	"node-herder/utils"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/olahol/melody"
)

func TestHubNewClientEventsAreReceived(t *testing.T) {

	var expectedPayload = []byte("{\"battery\":100,\"humidity\":60.4,\"last_seen\":\"2023-06-27T15:33:24+01:00\",\"linkquality\":40,\"temperature\":24,\"voltage\":3000}")
	var expectedMessage = make(map[string]interface{})
	json.Unmarshal(expectedPayload, &expectedMessage)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	h := api.NewWsHandler(wsHub)

	for i := 0; i < 4; i++ {
		s, wsConn := NewTestWsServer(t, h)
		time.Sleep(100 * time.Millisecond)

		er := wsHub.Broadcast(ws.DeviceUpdated, expectedPayload)
		if er != nil {
			t.Fatalf("hub broadcast failed  %v", er)
		}
		reply := receiveWSMessage(t, wsConn)
		gotType := reply["type"]

		if gotType != ws.DeviceUpdated {
			t.Fatalf("Expected type %+v', got '%+v'", ws.DeviceUpdated, gotType)
		}

		gotDataMap, ok := reply["payload"].(map[string]interface{})
		if !ok {
			gotDataStr, okStr := reply["payload"].(string)
			if okStr {
				if err := json.Unmarshal([]byte(gotDataStr), &gotDataMap); err != nil {
					t.Fatalf("Failed to unmarshal payload string: %v", err)
				}
			} else {
				t.Fatalf("Expected payload to be map[string]interface{} or string, got %T", reply["payload"])
			}
		}

		if !reflect.DeepEqual(gotDataMap, expectedMessage) {
			t.Fatalf("Expected message %+v', got '%+v'", expectedMessage, gotDataMap)
		}

		defer s.Close()
		defer func() { _ = wsConn.Close() }()
	}

	defer wsHub.Close()

}

func TestHandlingLoadAutomationsMessage(t *testing.T) {

	wsHub := ws.NewWsHub()
	wsHub.Start()

	// input data
	inputTriggers := createTestAutomation()

	wsHub.OnLoadAutomations(func() interface{} {
		return inputTriggers
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer wsHub.Close()
	defer s.Close()
	//defer wsConn.Close()

	wsData := &ws.EventMessage{Type: ws.LoadAutomations, Payload: nil}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.Automations {
		t.Fatalf("Expected type %v', got '%+v'", ws.LoadAutomations, event.Type)
	}

	// output data
	var triggers []*automations.Device

	bytes, _ := json.Marshal(event.Payload)
	err = json.Unmarshal(bytes, &triggers)
	if err != nil {
		t.Fatal(err)
	}
	//

	for idx, trigger := range triggers {

		inputTrigger := inputTriggers[idx]
		if trigger.Enabled != inputTrigger.Enabled {
			t.Fatalf("unexpected trigger.Enabled value")
		}
		if trigger.FriendlyName != inputTrigger.FriendlyName {
			t.Fatalf("unexpected trigger.Name value")
		}
		if trigger.Description != inputTrigger.Description {
			t.Fatalf("unexpected trigger.Description value")
		}
		for sidx, sensorTrigger := range trigger.Triggers {
			inputSensorTrigger := inputTrigger.Triggers[sidx]

			if sensorTrigger.GetName() != inputSensorTrigger.GetName() {
				t.Fatalf("unexpected sensorTrigger.Name value")
			}

			for aidx, action := range sensorTrigger.GetActions() {
				sensorTriggerAction := action.(*automations.MqttTriggerAction)
				inputAction := inputSensorTrigger.GetActions()[aidx].(*automations.MqttTriggerAction)

				for eidx, expose := range inputAction.Exposes {
					if sensorTriggerAction.Exposes[eidx].Name != expose.Name {
						t.Fatalf("unexpected property.Name value")
					}
					if sensorTriggerAction.Exposes[eidx].Data != expose.Data {
						t.Fatalf("unexpected property.Data value")
					}
				}

				if inputAction.Delay != nil {
					if sensorTriggerAction.Delay.Unit != inputAction.Delay.Unit {
						t.Fatalf("unexpected action.Delay.Unit value")
					}
					if sensorTriggerAction.Delay.Value != inputAction.Delay.Value {
						t.Fatalf("unexpected action.Delay.Value value")
					}
				}
			}

			for cidx, condition := range sensorTrigger.GetConditions() {
				if condition.GetType() == automations.ExposeConditionType {
					sensorCondition := condition.(*automations.ExposeCondition)
					inputCondition := inputSensorTrigger.GetConditions()[cidx].(*automations.ExposeCondition)
					if sensorCondition.EqualityOperator != inputCondition.EqualityOperator {
						t.Fatalf("unexpected condition.EqualityOperator  value")
					}
					if sensorCondition.Value != inputCondition.Value {
						t.Fatalf("unexpected condition.Value  value")
					}
					if sensorCondition.Name != inputCondition.Name {
						t.Fatalf("unexpected condition.Name  value")
					}
					// if inputCondition.TimeRange != nil {
					// 	if inputCondition.TimeRange.StartAt != sensorCondition.TimeRange.StartAt {
					// 		t.Fatalf("unexpected imeRange.StartAt  value")
					// 	}

					// 	if inputCondition.TimeRange.EndAt != sensorCondition.TimeRange.EndAt {
					// 		t.Fatalf("unexpected imeRange.StEndAtartAt  value")
					// 	}

					// }
				}
			}
		}
	}
}

// func TestHandlingLoadHubStatesMessage(t *testing.T) {
// 	wsHub := ws.NewWsHub()
// 	wsHub.Start()

// 	inputDevices := createTestDevices()
// 	wsHub.OnLoadDevices(func() interface{} {
// 		return inputDevices
// 	})

// 	inputAppConfig := createAppconfig()
// 	wsHub.OnLoadAppConfig(func() (interface{}, error) {
// 		return inputAppConfig, nil
// 	})

// 	h := api.NewWsHandler(wsHub)
// 	s, wsConn := NewTestWsServer(t, h)

// 	wsData := &ws.EventMessage{Type: ws.LoadHubState, Payload: nil}
// 	msg, err := wsData.MarshalJSON()
// 	if err != nil {
// 		t.Fatal(err.Error())
// 	}

// 	SendMessage(t, wsConn, msg)

// 	_, m, err := wsConn.ReadMessage()
// 	if err != nil {
// 		t.Fatalf("%v", err)
// 	}

// 	var event ws.EventMessage
// 	err = json.Unmarshal(m, &event)
// 	if err != nil {
// 		t.Fatal(err)
// 	}

// 	if event.Type != ws.HubState {
// 		t.Fatalf("Expected type %v', got '%+v'", ws.HubState, event.Type)
// 	}

// 	var hubState *hub.HubState

// 	bytes, _ := json.Marshal(event.Payload)
// 	err = json.Unmarshal(bytes, &hubState)
// 	if err != nil {
// 		t.Fatal(err)
// 	}

// 	// assert devices
// 	for idx, device := range hubState.Devices {

// 		inputDevice := inputDevices[idx]
// 		if device.Id != inputDevice.Id {
// 			t.Fatalf("unexpected device.Id value")
// 		}
// 		if device.FriendlyName != inputDevice.FriendlyName {
// 			t.Fatalf("unexpected device.FriendlyName value")
// 		}
// 		if device.Description != inputDevice.Description {
// 			t.Fatalf("unexpected device.Description value")
// 		}
// 		if device.ConnectionType != inputDevice.ConnectionType {
// 			t.Fatalf("unexpected device.ConnectionType value")
// 		}
// 		if device.PowerSource != inputDevice.PowerSource {
// 			t.Fatalf("unexpected device.PowerSource value")
// 		}
// 		for eidx, expose := range device.Exposes {
// 			inputExpose := inputDevice.Exposes[eidx]

// 			if expose.Name != inputExpose.Name {
// 				t.Fatalf("unexpected expose.Name value")
// 			}
// 			if expose.Description != inputExpose.Description {
// 				t.Fatalf("unexpected expose.Description value")
// 			}
// 			if expose.Data != inputExpose.Data {
// 				t.Fatalf("unexpected expose.Data value")
// 			}
// 			if expose.Unit != inputExpose.Unit {
// 				t.Fatalf("unexpected expose.Unit value")
// 			}
// 			if expose.Type != inputExpose.Type {
// 				t.Fatalf("unexpected expose.Type value")
// 			}

// 			if expose.Category != inputExpose.Category {
// 				t.Fatalf("unexpected expose.Category value")
// 			}
// 			for pidx, property := range expose.Attributes {
// 				inputproperty := inputExpose.Attributes[pidx]
// 				if property != inputproperty {
// 					t.Fatalf("unexpected attribute value")
// 				}
// 			}

// 			for pidx, value := range expose.Values {
// 				inputValue := inputExpose.Values[pidx]
// 				if value != inputValue {
// 					t.Fatalf("unexpected value")
// 				}
// 			}

// 			if len(inputExpose.Values) != 0 {

// 				if len(expose.Values) != len(inputExpose.Values) {
// 					t.Fatalf("unexpected expose.Values length")
// 				}

// 				for idx, value := range expose.Values {
// 					if value != inputExpose.Values[idx] {
// 						t.Fatalf("unexpected expose.Values %d", value)
// 					}
// 				}
// 			}
// 		}
// 	}

// 	// assert app config
// 	if len(hubState.Config.Hub.Devices.Overrides) != len(inputAppConfig.Hub.Devices.Overrides) {
// 		t.Fatalf("Expected numer of appconfig devices. want %v', got '%v'", len(inputAppConfig.Hub.Devices.Overrides), len(hubState.Config.Hub.Devices.Overrides))
// 	}
// 	for id, d := range inputAppConfig.Hub.Devices.Overrides {
// 		gotDeviceConfig := hubState.Config.Hub.Devices.Overrides[id]
// 		if d.Id != gotDeviceConfig.Id {
// 			t.Fatalf("Expected device id %v', got '%v'", d.Id, gotDeviceConfig.Id)
// 		}
// 		if d.Disabled != gotDeviceConfig.Disabled {
// 			t.Fatalf("Expected Disabled %v', got '%v'", d.Disabled, gotDeviceConfig.Disabled)
// 		}
// 		if d.MetricsEnabled != gotDeviceConfig.MetricsEnabled {
// 			t.Fatalf("Expected MetricsEnabled %v', got '%v'", d.MetricsEnabled, gotDeviceConfig.MetricsEnabled)
// 		}

// 		if d.RateLimit.Value != gotDeviceConfig.RateLimit.Value {
// 			t.Fatalf("Expected RateLimit.Value %v', got '%v'", d.RateLimit.Value, gotDeviceConfig.RateLimit.Value)
// 		}
// 		if d.RateLimit.Unit != gotDeviceConfig.RateLimit.Unit {
// 			t.Fatalf("Expected RateLimit.Unit %v', got '%v'", d.RateLimit.Unit, gotDeviceConfig.RateLimit.Unit)
// 		}
// 	}
// 	defer s.Close()
// 	defer func() { _ = wsConn.Close() }()
// 	defer wsHub.Close()

// }

// TODO:
// func TestHandlingLoadDeviceMessage(t *testing.T) {

// 	wsHub := ws.NewWsHub()

// 	// input data
// 	inputDevice := createDevice1()

// 	deviceName := "test Device 1"
// 	wsHub.OnLoadDevice(func(string) (interface{}, error) {
// 		return inputDevice, nil
// 	})

// 	h := api.NewWsHandler(wsHub)
// 	s, wsConn := NewTestWsServer(t, h)

// 	wsData := &ws.EventMessage{Type: ws.LoadDevice, Payload: nil}
// 	msg, err := wsData.MarshalJSON()
// 	if err != nil {
// 		t.Fatalf(err.Error())
// 	}

// 	SendMessage(t, wsConn, msg)

// 	_, m, err := wsConn.ReadMessage()
// 	if err != nil {
// 		t.Fatalf("%v", err)
// 	}

// 	var event ws.EventMessage
// 	err = json.Unmarshal(m, &event)
// 	if err != nil {
// 		t.Fatal(err)
// 	}

// 	if event.Type != ws.Devices {
// 		t.Fatalf("Expected type %v', got '%+v'", ws.Devices, event.Type)
// 	}

// 	// output data
// 	var resultDevices []*devices.Device

// 	bytes, _ := json.Marshal(event.Payload)
// 	err = json.Unmarshal(bytes, &resultDevices)
// 	if err != nil {
// 		t.Fatal(err)
// 	}
// 	//

// 	for idx, device := range resultDevices {

// 		inputDevice := inputDevices[idx]
// 		if device.Id != inputDevice.Id {
// 			t.Fatalf("unexpected device.Id value")
// 		}
// 		if device.FriendlyName != inputDevice.FriendlyName {
// 			t.Fatalf("unexpected device.FriendlyName value")
// 		}
// 		if device.Description != inputDevice.Description {
// 			t.Fatalf("unexpected device.Description value")
// 		}
// 		if device.ConnectionType != inputDevice.ConnectionType {
// 			t.Fatalf("unexpected device.ConnectionType value")
// 		}
// 		if device.PowerSource != inputDevice.PowerSource {
// 			t.Fatalf("unexpected device.PowerSource value")
// 		}
// 		for eidx, expose := range device.Exposes {
// 			inputExpose := inputDevice.Exposes[eidx]

// 			if expose.Name != inputExpose.Name {
// 				t.Fatalf("unexpected expose.Name value")
// 			}
// 			if expose.Description != inputExpose.Description {
// 				t.Fatalf("unexpected expose.Description value")
// 			}
// 			if expose.Data != inputExpose.Data {
// 				t.Fatalf("unexpected expose.Data value")
// 			}
// 			if expose.Unit != inputExpose.Unit {
// 				t.Fatalf("unexpected expose.Unit value")
// 			}
// 			for pidx, property := range expose.Properties {
// 				inputproperty := inputExpose.Properties[pidx]
// 				if property != inputproperty {
// 					t.Fatalf("unexpected property value")
// 				}
// 			}
// 		}

// 	}

// 	defer s.Close()
// 	defer func() { _ = wsConn.Close() }()
// }

func TestSaveAutomation(t *testing.T) {
	testCases := []struct {
		err     error
		message string
	}{
		{err: nil, message: ws.Automations},
		{err: errors.New("error occurd"), message: ws.OperationFailed},
	}

	wsHub := ws.NewWsHub()
	wsHub.Start()

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	// input data
	inputAutomations := createTestAutomation()
	newItem := inputAutomations[0]

	for _, testCase := range testCases {
		wsHub.OnSaveAutomation(func(p interface{}) (interface{}, error) {
			return inputAutomations, testCase.err
		})

		wsData := &ws.EventMessage{Type: ws.SaveAutomation, Payload: newItem}
		msg, err := wsData.MarshalJSON()
		if err != nil {
			t.Fatal(err.Error())
		}

		SendMessage(t, wsConn, msg)

		_, m, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("%v", err)
		}

		var event ws.EventMessage
		err = json.Unmarshal(m, &event)
		if err != nil {
			t.Fatal(err)
		}

		if testCase.err != nil {
			response := event.Payload.(string)
			if response != testCase.err.Error() {
				t.Fatalf("Expected error %v', got '%+v'", testCase.err.Error(), response)
			}
		}
		if event.Type != testCase.message {
			t.Fatalf("Expected type %v', got '%+v'", testCase.message, event.Type)
		}
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()
	wsHub.Close()
}

func TestDeleteAutomation(t *testing.T) {

	// input data
	inputAutomations := createTestAutomation()
	newItem := inputAutomations[0]

	testCases := []struct {
		err     error
		message string
		payload interface{}
	}{
		{err: nil, message: ws.Automations, payload: newItem},
		{err: errors.New("error occured"), message: ws.OperationFailed, payload: newItem},
		{err: errors.New("payload is empty"), message: ws.OperationFailed, payload: nil},
	}

	wsHub := ws.NewWsHub()
	wsHub.Start()

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	for _, testCase := range testCases {
		wsHub.OnDeleteAutomation(func(p interface{}) (interface{}, error) {

			return inputAutomations, testCase.err
		})

		wsData := &ws.EventMessage{Type: ws.DeleteAutomation, Payload: testCase.payload}
		msg, err := wsData.MarshalJSON()
		if err != nil {
			t.Fatal(err.Error())
		}

		SendMessage(t, wsConn, msg)

		_, m, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("%v", err)
		}

		var event ws.EventMessage
		err = json.Unmarshal(m, &event)
		if err != nil {
			t.Fatal(err)
		}

		if testCase.err != nil {
			response := event.Payload.(string)
			if response != testCase.err.Error() {
				t.Fatalf("Expected error %v', got '%+v'", testCase.err.Error(), response)
			}
		}
		if event.Type != testCase.message {
			t.Fatalf("Expected type %v', got '%+v'", testCase.message, event.Type)
		}
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()
}

func TestDeleteAutomationTrigger(t *testing.T) {

	// input data
	inputAutomations := createTestAutomation()
	deviceTrigger := inputAutomations[0]

	payload := `{"automationId":"` + deviceTrigger.Id + `", "triggerId":1}`
	testCases := []struct {
		err     error
		message string
		payload interface{}
	}{
		{err: nil, message: ws.AutomationUpdated, payload: payload},
	}

	wsHub := ws.NewWsHub()
	wsHub.Start()

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	for _, testCase := range testCases {
		wsHub.OnDeleteAutomationTrigger(func(p interface{}) (interface{}, error) {

			bytes := []byte(p.(string))
			payload := make(map[string]interface{})

			err := json.Unmarshal(bytes, &payload)

			if err != nil {
				fmt.Println(err.Error())
				return nil, errors.New("delete automation trigger failed. Invalid payload type")
			}

			automationId := payload["automationId"].(string)
			triggerId, err := strconv.Atoi(fmt.Sprint(payload["triggerId"]))
			if err != nil {
				fmt.Println(err.Error())
				return nil, errors.New("delete automation trigger failed. Invalid triggerId type")
			}

			fmt.Println("automationId:", automationId, "triggerId:", triggerId)
			for _, inputAutomation := range inputAutomations {
				if inputAutomation.Id == automationId {

					origSize := len(inputAutomation.Triggers)
					inputAutomation.Triggers = append(inputAutomation.Triggers[:triggerId], inputAutomation.Triggers[triggerId+1:]...)

					if len(inputAutomation.Triggers) == origSize {
						return nil, fmt.Errorf("delete automation trigger failed. original size is equal to new size")
					}

					return inputAutomation, nil

				}
			}

			return nil, testCase.err
		})

		wsData := &ws.EventMessage{Type: ws.DeleteAutomationTrigger, Payload: testCase.payload}
		msg, err := wsData.MarshalJSON()
		if err != nil {
			t.Fatal(err.Error())
		}

		SendMessage(t, wsConn, msg)

		_, m, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("%v", err)
		}

		var event ws.EventMessage
		err = json.Unmarshal(m, &event)
		if err != nil {
			t.Fatal(err)
		}

		if testCase.err != nil {
			response := event.Payload.(string)
			if response != testCase.err.Error() {
				t.Fatalf("Expected error %v', got '%+v'", testCase.err.Error(), response)
			}
		}
		if event.Type != testCase.message {
			t.Fatalf("Expected type %v', got '%+v'", testCase.message, event.Type)
		}
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()
}

func TestLoadAppConfigMessage(t *testing.T) {

	inputAppConfig := createAppconfig()
	wsHub := ws.NewWsHub()
	wsHub.Start()

	wsHub.OnLoadAppConfig(func() (interface{}, error) {
		return inputAppConfig, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer wsHub.Close()
	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	wsData := &ws.EventMessage{Type: ws.LoadAppconfig, Payload: nil}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.AppConfig {
		t.Fatalf("Expected type %v', got '%v'", ws.AppConfig, event.Type)
	}

	// output data
	var resultAppConfig *settings.AppConfig

	bytes, _ := json.Marshal(event.Payload)
	err = json.Unmarshal(bytes, &resultAppConfig)
	if err != nil {
		t.Fatal(err)
	}

	if len(resultAppConfig.Hub.Devices.Overrides) != len(inputAppConfig.Hub.Devices.Overrides) {
		t.Fatalf("Expected numer of appconfig devices. want %v', got '%v'", len(inputAppConfig.Hub.Devices.Overrides), len(resultAppConfig.Hub.Devices.Overrides))
	}
	for id, d := range inputAppConfig.Hub.Devices.Overrides {
		gotDeviceConfig := resultAppConfig.Hub.Devices.Overrides[id]
		if d.Id != gotDeviceConfig.Id {
			t.Fatalf("Expected device id %v', got '%v'", d.Id, gotDeviceConfig.Id)
		}
		if d.Disabled != gotDeviceConfig.Disabled {
			t.Fatalf("Expected Disabled %v', got '%v'", d.Disabled, gotDeviceConfig.Disabled)
		}
		if d.MetricsEnabled != gotDeviceConfig.MetricsEnabled {
			t.Fatalf("Expected MetricsEnabled %v', got '%v'", d.MetricsEnabled, gotDeviceConfig.MetricsEnabled)
		}

	}
}

func TestSaveConfigMessage(t *testing.T) {

	inputAppConfig := createAppconfig()

	modifiedHistory := inputAppConfig.Hub.History
	modifiedHistory.ExpireAt = utils.IntervalFromDays(7891)
	modifiedHistory.SleepTimeout = utils.IntervalFromHours(123)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wsHub.OnSaveHistoryConfig(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := &settings.HistoryConfig{}

		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			fmt.Println(err.Error())
			return errors.New("save device config failed. Invalid payload type")
		}

		if payload.ExpireAt.Value != modifiedHistory.ExpireAt.Value {
			t.Fatalf("Expected history ExpireAt Value %v', got '%v'", modifiedHistory.ExpireAt.Value, payload.ExpireAt.Value)
		}

		if payload.ExpireAt.Unit != modifiedHistory.ExpireAt.Unit {
			t.Fatalf("Expected history ExpireAt unit %v', got '%v'", modifiedHistory.ExpireAt.Unit, payload.ExpireAt.Unit)
		}
		if payload.SleepTimeout.Value != modifiedHistory.SleepTimeout.Value {
			t.Fatalf("Expected history SleepTimeout value %v', got '%v'", modifiedHistory.SleepTimeout.Value, payload.SleepTimeout.Value)
		}

		if payload.SleepTimeout.Unit != modifiedHistory.SleepTimeout.Unit {
			t.Fatalf("Expected history SleepTimeout unit %v', got '%v'", modifiedHistory.SleepTimeout.Unit, payload.SleepTimeout.Unit)
		}
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(modifiedHistory)
	wsData := &ws.EventMessage{Type: ws.SaveHistoryConfig, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestSaveHubSettingsBroadcastsAppConfig(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()
	wsHub.OnSaveHubSettings(func(p interface{}) (interface{}, error) {
		fields, ok := p.(map[string]interface{})
		if !ok {
			t.Fatalf("payload type = %T", p)
		}
		if fields["timezone"] != "Europe/Berlin" || fields["baseTopic"] != "home/zigbee" {
			t.Fatalf("payload = %+v", fields)
		}
		config := createAppconfig()
		config.Hub.Timezone = "Europe/Berlin"
		config.MQTT = &settings.MQTTConfig{BaseTopic: "home/zigbee"}
		return config, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)
	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	wsData := &ws.EventMessage{
		Type:    ws.SaveHubSettings,
		Payload: map[string]string{"timezone": "Europe/Berlin", "baseTopic": "home/zigbee"},
	}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	SendMessage(t, wsConn, msg)

	_, raw, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var event ws.EventMessage
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.AppConfig {
		t.Fatalf("event type = %q, want %q", event.Type, ws.AppConfig)
	}
	rawPayload, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var config settings.AppConfig
	if err := json.Unmarshal(rawPayload, &config); err != nil {
		t.Fatal(err)
	}
	if config.Hub.Timezone != "Europe/Berlin" || config.MQTT == nil || config.MQTT.BaseTopic != "home/zigbee" {
		t.Fatalf("app config = %+v", config)
	}
}

func TestSaveAssistantConfigMessage(t *testing.T) {

	inputAppConfig := createAppconfig()

	modifiedAssistant := inputAppConfig.Hub.Assistant
	modifiedAssistant.Url = "http://localhost:8080/v1/chat/completions"

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wsHub.OnSaveAssistantConfig(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := &settings.AssistantConfig{}

		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			fmt.Println(err.Error())
			return errors.New("save assistant config failed. Invalid payload type")
		}

		if payload.Url != modifiedAssistant.Url {
			t.Fatalf("Expected assistant Url %v', got '%v'", modifiedAssistant.Url, payload.Url)
		}

		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(modifiedAssistant)
	wsData := &ws.EventMessage{Type: ws.SaveAssistantConfig, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestObservationCalibrationMessagesDispatchAndReject(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()
	defer func() { _ = wsHub.Close() }()

	saved := 0
	reset := 0
	wsHub.OnSaveObservationCalibration(func(payload interface{}) error {
		fields, ok := payload.(map[string]interface{})
		if !ok {
			return errors.New("invalid calibration payload")
		}
		if fields["pathLossExponent"] == float64(0) {
			return errors.New("invalid calibration")
		}
		saved++
		return nil
	})
	wsHub.OnResetObservationCalibration(func() error {
		reset++
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)
	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	send := func(eventType string, payload map[string]interface{}) string {
		t.Helper()
		message, err := (&ws.EventMessage{Type: eventType, Payload: payload}).MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		SendMessage(t, wsConn, message)
		var reply ws.EventMessage
		_, raw, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("read reply: %v", err)
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatalf("decode reply: %v", err)
		}
		return reply.Type
	}

	if got := send(ws.SaveObservationCalibration, map[string]interface{}{
		"txPowerAt1m": -60.0, "pathLossExponent": 2.6,
	}); got != ws.OperationSuccess {
		t.Fatalf("save reply = %q, want %q", got, ws.OperationSuccess)
	}
	if got := send(ws.ResetObservationCalibration, map[string]interface{}{}); got != ws.OperationSuccess {
		t.Fatalf("reset reply = %q, want %q", got, ws.OperationSuccess)
	}
	if got := send(ws.SaveObservationCalibration, map[string]interface{}{
		"txPowerAt1m": -60.0, "pathLossExponent": 0.0,
	}); got != ws.OperationFailed {
		t.Fatalf("invalid save reply = %q, want %q", got, ws.OperationFailed)
	}
	if saved != 1 || reset != 1 {
		t.Fatalf("saved/reset calls = %d/%d, want 1/1", saved, reset)
	}
}

func TestSaveDeviceConfigOverridesMessage(t *testing.T) {

	inputAppConfig := createAppconfig()

	modifiedDevConfig := inputAppConfig.Hub.Devices.Overrides["x0333444"]
	wsHub := ws.NewWsHub()
	wsHub.Start()

	wsHub.OnSaveDeviceConfigOverride(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := &settings.DeviceConfig{}

		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			fmt.Println(err.Error())
			return errors.New("save device config failed. Invalid payload type")
		}

		if payload.Id != modifiedDevConfig.Id {
			t.Fatalf("Expected device id %v', got '%v'", modifiedDevConfig.Id, payload.Id)
		}
		if payload.Disabled != modifiedDevConfig.Disabled {
			t.Fatalf("Expected disabled%v', got '%v'", modifiedDevConfig.Disabled, payload.Disabled)
		}

		if payload.MetricsEnabled != modifiedDevConfig.MetricsEnabled {
			t.Fatalf("Expected MetricsEnabled %v', got '%v'", modifiedDevConfig.MetricsEnabled, payload.MetricsEnabled)
		}

		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(modifiedDevConfig)
	wsData := &ws.EventMessage{Type: ws.SaveDeviceConfigOverride, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestDeleteDeviceConfigOverridesMessage(t *testing.T) {

	wsHub := ws.NewWsHub()
	wsHub.Start()

	req := make(map[string]interface{})
	req["id"] = "x0333444"
	wsHub.OnDeleteDeviceConfigOverride(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := make(map[string]interface{})

		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			fmt.Println(err.Error())
			return errors.New("OnDeleteDeviceConfigOverride failed. Invalid payload type")
		}

		id := payload["id"].(string)
		if id != "x0333444" {
			t.Fatalf("Expected device id %v', got '%v'", "x0333444", id)
		}
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(req)
	wsData := &ws.EventMessage{Type: ws.DeleteDeviceConfigOverride, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestSaveDeviceConfigDefaultsMessage(t *testing.T) {

	appConfig := settings.NewAppConfig()

	defaults := settings.DefaultDeviceConfig()
	defaults.Disabled = true
	defaults.MetricsEnabled = true

	appConfig.Hub.Devices.Defaults = defaults

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wsHub.OnSaveDeviceConfigDefaults(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := &settings.DeviceConfig{}

		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			fmt.Println(err.Error())
			return errors.New("save device config failed. Invalid payload type")
		}

		if payload.Id != defaults.Id {
			t.Fatalf("Expected device id %v', got '%v'", defaults.Id, payload.Id)
		}
		if payload.Disabled != defaults.Disabled {
			t.Fatalf("Expected disabled%v', got '%v'", defaults.Disabled, payload.Disabled)
		}

		if payload.MetricsEnabled != defaults.MetricsEnabled {
			t.Fatalf("Expected MetricsEnabled %v', got '%v'", defaults.MetricsEnabled, payload.MetricsEnabled)
		}

		if !reflect.DeepEqual(payload.DefaultDebounceByCategory, defaults.DefaultDebounceByCategory) {
			t.Fatalf("Expected DefaultDebounceByCategory %v', got '%v'", defaults.DefaultDebounceByCategory, payload.DefaultDebounceByCategory)
		}

		if payload.DebounceOverrides != nil {
			t.Fatalf("Expected DebounceOverrides %v', got '%v'", defaults.DebounceOverrides, payload.DebounceOverrides)
		}
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(defaults)
	wsData := &ws.EventMessage{Type: ws.SaveDeviceConfigDefaults, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestHandleBridgeDeviceRemoveMessage(t *testing.T) {
	wg := &sync.WaitGroup{}
	wg.Add(1)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	deviceId := "x0123456"
	forceRemove := true

	wsHub.OnDeviceRemove(func(p interface{}) error {

		bytes := []byte(p.(string))

		req := devices.DeviceRemoveRequest{}
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return errors.New("device remove failed. Invalid payload type")
		}

		if req.ID != deviceId {
			t.Fatalf("Expected device id %v', got '%v'", deviceId, req.ID)
		}

		if req.Force != forceRemove {
			t.Fatalf("Expected forceRemove %v', got '%v'", forceRemove, req.Force)
		}

		wg.Done()
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(devices.NewDeviceRemoveRequest(deviceId, forceRemove))

	wsData := &ws.EventMessage{Type: ws.DeviceRemove, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	// we dont send back response so just assert the logic in the hanlder
	wg.Wait()
}

func TestHandlerLoadDashboardGroupsMessage(t *testing.T) {
	wg := &sync.WaitGroup{}
	wg.Add(1)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wantDashboardGroups := utils_test.CreateDashboardGroups()
	wsHub.OnLoadDashboardGroups(func() (interface{}, error) {
		return wantDashboardGroups, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	wsData := &ws.EventMessage{Type: ws.LoadDashboardGroups, Payload: nil}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)
	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.DashboardGroups {
		t.Fatalf("Expected type %v', got '%v'", ws.DashboardGroups, event.Type)
	}

	// parse response
	var gotDashboardGroups map[string]*settings.DashboardGroup

	bytes, _ := json.Marshal(event.Payload)
	err = json.Unmarshal(bytes, &gotDashboardGroups)
	if err != nil {
		t.Fatal(err)
	}

	utils_test.CompareDashboardGroups(t, wantDashboardGroups, gotDashboardGroups)
}

func TestHandlerRenameDashboardGroupsMessage(t *testing.T) {

	wg := &sync.WaitGroup{}
	wg.Add(1)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wantDashboardGroups := utils_test.CreateDashboardGroups()
	wsHub.OnRenameDashboardGroup(func(p interface{}) (interface{}, error) {
		req := devices.DashboardGroupRenameRequest{}
		bytes := []byte(p.(string))
		err := json.Unmarshal(bytes, &req)
		if err != nil {
			return nil, fmt.Errorf("OnRenameDashboardGroup failed. Invalid payload type : %v ", err.Error())
		}

		if req.NewName != "new_group1" {
			t.Fatalf("Expected new name %v', got '%v'", "new_group1", req.NewName)
		}
		if req.OldName != "group1" {
			t.Fatalf("Expected old name %v', got '%v'", "group1", req.OldName)
		}

		wantDashboardGroups["new_group1"] = wantDashboardGroups["group1"]
		delete(wantDashboardGroups, "group1")

		wg.Done()
		return wantDashboardGroups["new_group1"], nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	req := devices.DashboardGroupRenameRequest{}
	req.OldName = "group1"
	req.NewName = "new_group1"
	reqBytes, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err.Error())
	}

	wsData := &ws.EventMessage{Type: ws.RenameDashboardGroup, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)
	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}

	if wantDashboardGroups["new_group1"] == nil {
		t.Fatalf("Expected group %v to be present", "new_group1")
	}

	if wantDashboardGroups["group1"] != nil {
		t.Fatalf("Expected group %v to be deleted", "group1")
	}

	wg.Wait()
}

func TestHandlerImportDashboardGroupsMessage(t *testing.T) {
	wg := &sync.WaitGroup{}
	wg.Add(2)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	wantDashboardGroups := utils_test.CreateDashboardGroups()
	wsHub.OnImportDashboardGroups(func(p interface{}) error {

		bytes := []byte(p.(string))

		gotDashboardGroups := map[string]*settings.DashboardGroup{}
		err := json.Unmarshal(bytes, &gotDashboardGroups)
		if err != nil {
			return errors.New("import dashboard groups failed. Invalid payload type")
		}

		utils_test.CompareDashboardGroups(t, wantDashboardGroups, gotDashboardGroups)
		wg.Done()

		return nil
	})

	wsHub.OnLoadDashboardGroups(func() (interface{}, error) {

		wg.Done()
		return wantDashboardGroups, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(wantDashboardGroups)

	wsData := &ws.EventMessage{Type: ws.ImportDashboardGroups, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)
	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.DashboardGroups {
		t.Fatalf("Expected type %v', got '%v'", ws.DashboardGroups, event.Type)
	}

	// parse response
	var gotDashboardGroups map[string]*settings.DashboardGroup

	bytes, _ := json.Marshal(event.Payload)
	err = json.Unmarshal(bytes, &gotDashboardGroups)
	if err != nil {
		t.Fatal(err)
	}

	utils_test.CompareDashboardGroups(t, wantDashboardGroups, gotDashboardGroups)
}

func TestHandleBridgeDeviceInterviewMessage(t *testing.T) {
	wg := &sync.WaitGroup{}
	wg.Add(1)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	deviceId := "x0123456"
	wsHub.OnDeviceInterview(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := make(map[string]interface{})

		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			fmt.Println(err.Error())
			return errors.New("delete automation trigger failed. Invalid payload type")
		}

		if payload["id"] != deviceId {
			t.Fatalf("Expected device id %v', got '%v'", deviceId, payload["id"])

		}
		wg.Done()
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(map[string]interface{}{"id": deviceId})
	wsData := &ws.EventMessage{Type: ws.DeviceInterview, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	// we dont send back response so just asset the logic in the hanlder
	wg.Wait()
}

func TestHandleBridgePermitJoin(t *testing.T) {
	wg := &sync.WaitGroup{}
	wg.Add(1)

	wsHub := ws.NewWsHub()
	wsHub.Start()

	req := make(map[string]interface{})
	req["value"] = true
	req["time"] = 10

	wsHub.OnBridgePermitJoin(func(p interface{}) error {

		bytes := []byte(p.(string))
		payload := make(map[string]interface{})

		err := json.Unmarshal(bytes, &payload)

		if err != nil {
			fmt.Println(err.Error())
			return errors.New("delete automation trigger failed. Invalid payload type")
		}

		if payload["value"] != true {
			t.Fatalf("Expected value %v', got '%v'", true, payload["value"])
		}

		if payload["time"] != float64(10) {
			t.Fatalf("Expected time %v', got '%v'", 10, payload["time"])
		}

		wg.Done()
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(req)
	wsData := &ws.EventMessage{Type: ws.BridgePermitJoin, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	// we dont send back response so just asset the logic in the hanlder
	wg.Wait()
}

func TestHandlingEnableRemoteLoggerMessage(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()
	req := &settings.LoggerConfig{EnableRemoteLogger: true, Level: "debug"}

	wsHub.OnSaveLoggerConfig(func(p interface{}) error {
		bytes := []byte(p.(string))
		payload := &settings.LoggerConfig{}
		err := json.Unmarshal(bytes, &payload)
		if err != nil {
			t.Fatal("enable remote logger failed. Invalid payload type")
		}

		if payload.EnableRemoteLogger != req.EnableRemoteLogger {
			t.Fatalf("enable remote logger failed. want %v got %v", req.EnableRemoteLogger, payload.EnableRemoteLogger)
		}
		if payload.Level != req.Level {
			t.Fatalf("level failed. want %v got %v", req.Level, payload.Level)
		}
		return nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	reqBytes, _ := json.Marshal(req)
	wsData := &ws.EventMessage{Type: ws.SaveLoggerConfig, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.OperationSuccess {
		t.Fatalf("Expected type %v', got '%v'", ws.OperationSuccess, event.Type)
	}
}

func TestHandlingLoadMetricsMessage(t *testing.T) {

	wsHub := ws.NewWsHub()
	wsHub.Start()

	now := time.Now()

	from := time.Date(now.Year(), now.Month(), now.Day(), 15, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, time.UTC)

	// input data
	expose1 := domain.NewExposeNumericMetricResult("temperature", domain.AggNone, from, to)
	timestamps := utils_test.CreateDateTimeTimestamps(1, 24, 1)
	values := utils_test.CreateFloatValues(24)
	for idx, value := range values {
		expose1.Add(value, timestamps[idx])
	}

	expose2 := domain.NewExposeBinaryMetricResult("presence", from, to).(*domain.ExposeBinaryEventsResult)
	timestamps2 := utils_test.CreateDateTimeTimestamps(1, 10, 1)
	values2 := utils_test.CreateBinaryBooleanValues(10)
	for idx, ts := range timestamps2 {
		val, _ := utils.ConvertToBool(values2[idx])

		expose2.Data = append(expose2.Data, &domain.BinaryEvent{
			Timestamp: ts.UnixMilli(),
			Value:     val,
		})
	}

	expose3 := domain.NewExposeEnumMetricResult("color_temp", from, to).(*domain.ExposeTimeRangeMetricsResult)
	timestamps3 := utils_test.CreateDateTimeTimestamps(1, 5, 1)
	values3 := utils_test.CreateEnumValues(5)
	expose3 = utils_test.AddBinaryDataToExposeMetricsResult(expose3, values3, timestamps3)

	viewMetrics := domain.NewDeviceMetricsResult("x01234")
	viewMetrics.Add(expose1)
	viewMetrics.Add(expose2)
	viewMetrics.Add(expose3)

	wsHub.OnLoadMetrics(func(p interface{}) (interface{}, error) {
		return viewMetrics, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	req := domain.LoadDeviceMetricsRequest{}
	req.Id = "x01234"
	req.From = from.UnixMilli()
	req.To = to.UnixMilli()
	reqBytes, err := utils_test.StructToBytes(req)
	if err != nil {
		t.Fatal(err.Error())
	}
	wsData := &ws.EventMessage{Type: ws.LoadMetrics, Payload: reqBytes}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.Metrics {
		t.Fatalf("Expected type %v', got '%v'", ws.Metrics, event.Type)
	}

	// output data
	var resultMetrics *domain.DeviceMetricsResult

	bytes, _ := json.Marshal(event.Payload)
	err = json.Unmarshal(bytes, &resultMetrics)
	if err != nil {
		t.Fatal(err)
	}
	if resultMetrics.DeviceId != viewMetrics.DeviceId {
		t.Fatalf("Expected result id %v', got '%v'", viewMetrics.DeviceId, resultMetrics.DeviceId)
	}
	if len(resultMetrics.Exposes) != len(viewMetrics.Exposes) {
		t.Fatalf("Expected numer of exposes %v', got '%v'", len(viewMetrics.Exposes), len(resultMetrics.Exposes))
	}
	for idx, gotExpose := range resultMetrics.Exposes {
		wantExpose := viewMetrics.Exposes[idx]

		if gotExpose.GetType() == "numeric" {
			utils_test.AssertNumericExposeMetricResults(wantExpose, gotExpose, t)
		} else if gotExpose.GetType() == "binary" {
			utils_test.AssertBinaryEventsExposeEvent(wantExpose, gotExpose, t)
		} else if gotExpose.GetType() == "enum" {
			utils_test.AssertTimeRangeExposeMetricResults(wantExpose, gotExpose, t)
		} else {
			t.Errorf("invalid expose type %v: ", gotExpose.GetType())
		}
	}
}

func SendMessage(t *testing.T, ws *websocket.Conn, msg []byte) {
	t.Helper()

	// m, err := json.Marshal(msg)
	// if err != nil {
	// 	t.Fatal(err)
	// }

	if err := ws.WriteMessage(websocket.TextMessage, msg); err != nil {
		t.Fatalf("%v", err)
	}
}

func receiveWSMessage(t *testing.T, ws *websocket.Conn) map[string]interface{} {
	t.Helper()

	_, m, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var payload interface{}
	err = json.Unmarshal(m, &payload)
	if err != nil {
		t.Fatal(err)
	}

	data, ok := payload.(map[string]interface{})
	if !ok {
		t.Errorf("error converting payload. want type map[string]interface{};  got %T", payload)
		return nil
	}

	return data
}

func NewTestWsServer(t *testing.T, h http.Handler) (*httptest.Server, *websocket.Conn) {
	t.Helper()

	s := httptest.NewServer(h)
	wsURL := httpToWs(t, s.URL)

	// melody marks its hub open from a goroutine started by New, so a dial right
	// after construction can be rejected as closed. It exposes no readiness
	// signal; retry only that handshake rejection, within a bounded deadline.
	deadline := time.Now().Add(2 * time.Second)
	for {
		ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err == nil {
			return s, ws
		}
		if !errors.Is(err, websocket.ErrBadHandshake) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func httpToWs(t *testing.T, s string) string {
	t.Helper()

	wsURL, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}

	switch wsURL.Scheme {
	case "http":
		wsURL.Scheme = "ws"
	case "https":
		wsURL.Scheme = "wss"
	}

	return wsURL.String()
}

func createAppconfig() *settings.AppConfig {
	appConfig := settings.NewAppConfig()
	deviceConfig := settings.NewDeviceConfig("x01234")
	deviceConfig.MetricsEnabled = true

	deviceConfig2 := settings.NewDeviceConfig("x0111222")
	deviceConfig2.MetricsEnabled = true
	appConfig.AddDeviceConfig(deviceConfig)

	deviceConfig3 := settings.NewDeviceConfig("x0333444")
	deviceConfig3.MetricsEnabled = false
	appConfig.AddDeviceConfig(deviceConfig3)
	return appConfig
}
func createTestDevices() []*devices.Device {
	all := []*devices.Device{}
	all = append(all, createDevice1())
	all = append(all, createDevice2())

	return all
}

func createDevice1() *devices.Device {
	device1 := devices.NewDevice("x01234")
	device1.FriendlyName = "test Device 1"
	device1.ConnectionType = "mqtt"
	device1.Description = "some test dev 1 description"
	device1.PowerSource = "mains"
	device1.LastSeen = time.Now().Format(time.RFC3339)
	device1.Exposes = make(map[string]*devices.Entity)

	ent1 := &devices.Entity{}
	ent1.Description = "temperature readings"
	ent1.Name = "temperature"
	ent1.Unit = "*c"
	ent1.Data.SetValue(50.0)

	ent2 := &devices.Entity{}
	ent2.Description = "humidity readings"
	ent2.Name = "humidity"
	ent2.Unit = "%"
	ent2.Data.SetValue(64.1)
	device1.Exposes["1"] = ent1
	device1.Exposes["2"] = ent2

	return device1
}

func createDevice2() *devices.Device {
	device := &devices.Device{}
	device.Id = "x34567"
	device.FriendlyName = "test Device 2"
	device.ConnectionType = "http"
	device.Description = "some test dev 2 description"
	device.PowerSource = "power"
	device.LastSeen = time.Now().Format(time.RFC3339)
	device.Exposes = make(map[string]*devices.Entity)

	ent1 := &devices.Entity{}
	ent1.Description = "smart light livining room"
	ent1.Name = "brightness"
	ent1.Data.SetValue(78.0)
	ent1.Category = bridge.MeasurementCategory
	ent1.Attributes = make(map[string]any)
	ent1.Type = bridge.NumericDataType
	ent1.Attributes["max"] = 255.0
	ent1.Attributes["min"] = 0.0

	device.Exposes["1"] = ent1

	return device
}

func createTestAutomation() []*automations.Device {
	mqtt := &mocks.MockMqttClient{}

	// create device trigger 1

	turnOffTrigger := createTriggerDelayTurnOffLightWithPresenceOff(mqtt, utils.IntervalFromMilliseconds(100))
	turnOnTriggerWithLux := createTriggerTurnOnLightWithPresenceOnAndLux(mqtt, 30.1)

	deviceTrigger := automations.NewDevice("human sensor")
	deviceTrigger.Description = "test human sensor automation"
	deviceTrigger.Triggers = []automations.Trigger{}
	deviceTrigger.Triggers = append(deviceTrigger.Triggers, turnOffTrigger)
	deviceTrigger.Triggers = append(deviceTrigger.Triggers, turnOnTriggerWithLux)

	// create device trigger 2
	turnOffTrigger2 := createTriggerDelayTurnOffLightWithPresenceOff(mqtt, utils.IntervalFromMinutes(5))
	turnOnTrigger := createTriggerTurnOnLightWithPresenceOn(mqtt)

	deviceTrigger2 := automations.NewDevice("Motion Sensor 2")
	deviceTrigger2.Description = "test outdoor motion sensor 2 automation"

	deviceTrigger2.Triggers = append(deviceTrigger2.Triggers, turnOffTrigger2)
	deviceTrigger2.Triggers = append(deviceTrigger2.Triggers, turnOnTrigger)

	var triggers []*automations.Device

	triggers = append(triggers, deviceTrigger)
	triggers = append(triggers, deviceTrigger2)
	//bytes, _ := json.Marshal(triggers)

	return triggers
}

func createTriggerTurnOnLightWithPresenceOnAndLux(mqtt mqtt.MqttClient, lux any) *automations.DeviceTrigger {
	// action = turn off light
	turnOnAction := automations.NewTriggerAction()
	turnOnAction.Exposes = []*automations.MqttTriggerActionExpose{
		{
			Name: "state",
			Data: true,
		},
	}

	turnOnAction.Delay = nil
	turnOnAction.Client = mqtt

	// Turn on sensor trigger
	turnOnTrigger := automations.NewDeviceTrigger("presence")
	turnOnTrigger.Actions = []automations.MqttAction{turnOnAction}

	// condition = presence = off && lux <= 30
	turnOnCondition := utils_test.NewExposeCondition("presence", true, "=")
	luxCondition := utils_test.NewExposeCondition("lux", lux, "<=")

	turnOnTrigger.Conditions = append(turnOnTrigger.Conditions, turnOnCondition)
	turnOnTrigger.Conditions = append(turnOnTrigger.Conditions, luxCondition)

	return turnOnTrigger
}

func createTriggerTurnOnLightWithPresenceOn(mqtt mqtt.MqttClient) *automations.DeviceTrigger {
	// action = turn off light
	turnOnAction := automations.NewTriggerAction()
	turnOnAction.Exposes = []*automations.MqttTriggerActionExpose{
		{
			Name: "state",
			Data: true,
		},
	}
	turnOnAction.Delay = nil
	turnOnAction.Client = mqtt

	// Turn on sensor trigger
	turnOnTrigger := automations.NewDeviceTrigger("presence")
	turnOnTrigger.Actions = []automations.MqttAction{turnOnAction}

	onTimeRange := automations.NewTimeRange("06:40", "17:15")
	turnOnCondition := utils_test.NewExposeCondition("presence", true, "=")
	clock := mocks.NewMockClock(
		func() time.Time { return time.Now() })
	turnOnTimerCondition := utils_test.NewTimeCondition(onTimeRange, clock)
	turnOnTrigger.Conditions = append(turnOnTrigger.Conditions, turnOnCondition)
	turnOnTrigger.Conditions = append(turnOnTrigger.Conditions, turnOnTimerCondition)
	return turnOnTrigger
}

func createTriggerDelayTurnOffLightWithPresenceOff(mqtt mqtt.MqttClient, delay *utils.TimeInterval) *automations.DeviceTrigger {

	// action = turn off light
	turnOffAction := automations.NewTriggerAction()
	turnOffAction.Exposes = []*automations.MqttTriggerActionExpose{
		{
			Name: "state",
			Data: false,
		},
	}

	turnOffAction.Delay = delay
	turnOffAction.Client = mqtt

	// Turn off sensor trigger
	turnOffTrigger := automations.NewDeviceTrigger("presence")
	turnOffTrigger.Actions = []automations.MqttAction{turnOffAction}

	// condition = presence == false
	onTimeRange := automations.NewTimeRange("11:13", "19:35")
	turnOffTimeAtCondition := utils_test.NewExposeCondition("presence", false, "=")
	clock := mocks.NewMockClock(
		func() time.Time { return time.Now() })

	turnOffTimerCondition := utils_test.NewTimeCondition(onTimeRange, clock)
	turnOffTrigger.Conditions = append(turnOffTrigger.Conditions, turnOffTimeAtCondition)
	turnOffTrigger.Conditions = append(turnOffTrigger.Conditions, turnOffTimerCondition)
	return turnOffTrigger
}

func TestLoadMCPStatusMessage(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()

	expectedStatus := map[string]interface{}{
		"enabled":          true,
		"name":             "Test Server",
		"version":          "1.0.0",
		"connectedClients": float64(5), // JSON unmarshals numbers as float64
	}

	wsHub.OnLoadMCPStatus(func() (interface{}, error) {
		return expectedStatus, nil
	})

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	wsData := &ws.EventMessage{Type: ws.LoadMCPStatus, Payload: nil}
	msg, err := wsData.MarshalJSON()
	if err != nil {
		t.Fatal(err.Error())
	}

	SendMessage(t, wsConn, msg)

	_, m, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("%v", err)
	}

	var event ws.EventMessage
	err = json.Unmarshal(m, &event)
	if err != nil {
		t.Fatal(err)
	}

	if event.Type != ws.MCPStatus {
		t.Fatalf("Expected type %v', got '%v'", ws.MCPStatus, event.Type)
	}

	bytes, _ := json.Marshal(event.Payload)
	var result map[string]interface{}
	err = json.Unmarshal(bytes, &result)
	if err != nil {
		t.Fatal(err)
	}

	if result["enabled"] != expectedStatus["enabled"] {
		t.Errorf("Expected enabled %v, got %v", expectedStatus["enabled"], result["enabled"])
	}
	if result["name"] != expectedStatus["name"] {
		t.Errorf("Expected name %v, got %v", expectedStatus["name"], result["name"])
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()
	wsHub.Close()
}

func TestRestartMCPMessage(t *testing.T) {
	testCases := []struct {
		err     error
		message string
	}{
		{err: nil, message: ws.MCPStatus},
		{err: errors.New("restart failed"), message: ws.OperationFailed},
	}

	wsHub := ws.NewWsHub()
	wsHub.Start()

	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)

	for _, testCase := range testCases {
		wsHub.OnRestartMCP(func() (interface{}, error) {
			return nil, testCase.err
		})

		wsData := &ws.EventMessage{Type: ws.RestartMCP, Payload: nil}
		msg, err := wsData.MarshalJSON()
		if err != nil {
			t.Fatal(err.Error())
		}

		SendMessage(t, wsConn, msg)

		_, m, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("%v", err)
		}

		var event ws.EventMessage
		err = json.Unmarshal(m, &event)
		if err != nil {
			t.Fatal(err)
		}

		if event.Type != testCase.message {
			t.Fatalf("Expected type %v', got '%v'", testCase.message, event.Type)
		}

		if testCase.err != nil {
			response := event.Payload.(string)
			if response != testCase.err.Error() {
				t.Fatalf("Expected error %v', got '%v'", testCase.err.Error(), response)
			}
		}
	}

	defer s.Close()
	defer func() { _ = wsConn.Close() }()
	wsHub.Close()
}

func TestWebSocketConcurrentClientLifecycle(t *testing.T) {
	endpoint := ws.NewWebSocket()
	const clients = 16
	received := make(chan struct{}, clients)
	endpoint.Start(func(*melody.Session, []byte) { received <- struct{}{} })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := endpoint.HandleRequest(w, r); err != nil {
			t.Errorf("upgrade: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var wg sync.WaitGroup
	defer func() { unblock(); _ = endpoint.Close(); wg.Wait() }()
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, []byte("ready")); err != nil {
				t.Error(err)
				return
			}
			<-release
			_, data, err := conn.ReadMessage()
			if err != nil {
				t.Error(err)
				return
			}
			var message ws.EventMessage
			if err := json.Unmarshal(data, &message); err != nil {
				t.Error(err)
				return
			}
			if message.Type != "fixture" || message.Payload != "unchanged" {
				t.Errorf("unexpected broadcast: %s", data)
			}
			if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
				t.Error(err)
			}
			// Drain disconnect notifications until the server acknowledges the close.
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					break
				}
			}
		}()
	}
	for i := 0; i < clients; i++ {
		select {
		case <-received:
		case <-time.After(5 * time.Second):
			t.Fatal("client readiness timed out")
		}
	}
	if err := endpoint.Broadcast("fixture", "unchanged"); err != nil {
		t.Fatal(err)
	}
	unblock()
	wg.Wait()
}

func TestCorrelatedDeviceConfigSaveResult(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			hub := ws.NewWsHub()
			var called atomic.Bool
			hub.OnSaveDeviceConfigOverride(func(payload interface{}) error {
				called.Store(true)
				fields, ok := payload.(map[string]interface{})
				if !ok {
					t.Fatal("configuration payload type")
				}
				if _, exists := fields["requestId"]; exists {
					t.Fatal("transport metadata reached settings callback")
				}
				if fields["id"] != "radar" {
					t.Fatal("wrong device")
				}
				if fail {
					return errors.New("private storage path /household/config")
				}
				return nil
			})
			hub.Start()
			server, conn := NewTestWsServer(t, api.NewWsHandler(hub))
			defer server.Close()
			defer conn.Close()
			defer hub.Close()
			if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			payload := map[string]interface{}{"requestId": "00000000-0000-0000-0000-000000000001", "id": "radar", "disabled": false}
			message, err := json.Marshal(ws.EventMessage{Type: ws.SaveDeviceConfigOverride, Payload: payload})
			if err != nil {
				t.Fatal(err)
			}
			SendMessage(t, conn, message)
			reply := receiveWSMessage(t, conn)
			if !called.Load() || reply["type"] != ws.DeviceConfigSaveResult {
				t.Fatal(reply)
			}
			result := reply["payload"].(map[string]interface{})
			if result["requestId"] != payload["requestId"] || result["deviceId"] != "radar" || result["success"] != !fail {
				t.Fatal(result)
			}
			if fail {
				if text, ok := result["error"].(string); !ok || text == "" || strings.Contains(text, "/household") {
					t.Fatal("storage internals exposed", result)
				}
			}
		})
	}
}

func TestInvalidCorrelatedDeviceConfigSaveDoesNotPersist(t *testing.T) {
	hub := ws.NewWsHub()
	var called atomic.Bool
	hub.OnSaveDeviceConfigOverride(func(interface{}) error { called.Store(true); return nil })
	hub.Start()
	server, conn := NewTestWsServer(t, api.NewWsHandler(hub))
	defer server.Close()
	defer conn.Close()
	defer hub.Close()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	message, err := json.Marshal(ws.EventMessage{Type: ws.SaveDeviceConfigOverride, Payload: map[string]interface{}{"requestId": "invalid", "id": "radar"}})
	if err != nil {
		t.Fatal(err)
	}
	SendMessage(t, conn, message)
	reply := receiveWSMessage(t, conn)
	if called.Load() || reply["type"] != ws.OperationFailed {
		t.Fatal("invalid request persisted", reply)
	}
}

// --- Correlated request/reply (spec 076) ---

// correlatedClient owns one read goroutine so the test can wait for a frame and assert
// silence without setting a read deadline: gorilla leaves a connection unusable after
// a deadline expires, which would mask a healthy socket behind the next assertion.
type correlatedClient struct {
	conn   *websocket.Conn
	frames chan []byte
	errs   chan error
}

func newCorrelatedClient(t *testing.T, conn *websocket.Conn) *correlatedClient {
	t.Helper()
	client := &correlatedClient{conn: conn, frames: make(chan []byte, 16), errs: make(chan error, 1)}
	go func() {
		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				client.errs <- err
				return
			}
			client.frames <- message
		}
	}()
	return client
}

// expectFrame reads one frame, requires its type, and returns the decoded envelope.
func (c *correlatedClient) expectFrame(t *testing.T, wantType string) map[string]interface{} {
	t.Helper()
	select {
	case message := <-c.frames:
		var frame map[string]interface{}
		if err := json.Unmarshal(message, &frame); err != nil {
			t.Fatalf("decoding %q frame: %v", wantType, err)
		}
		if frame["type"] != wantType {
			t.Fatalf("frame type = %v, want %q (frame %s)", frame["type"], wantType, message)
		}
		return frame
	case err := <-c.errs:
		t.Fatalf("reading %q frame: %v", wantType, err)
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %q frame", wantType)
	}
	return nil
}

// expectNoFrame asserts no frame arrives within the wait window. Reading stays possible
// afterwards because no socket deadline is involved.
func (c *correlatedClient) expectNoFrame(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case message := <-c.frames:
		t.Fatalf("unexpected frame: %s", message)
	case err := <-c.errs:
		t.Fatalf("socket failed instead of staying silent: %v", err)
	case <-time.After(wait):
	}
}

// newCorrelatedClients starts two independent browser-style WebSocket clients on one
// hub. Each client proves its own session is registered with a *correlated* status
// request: only that client can receive the reply, so the helper cannot consume another
// session's frame or depend on broadcast timing.
func newCorrelatedClients(t *testing.T, hub ws.EventHub) (*correlatedClient, *correlatedClient) {
	t.Helper()
	handler := api.NewWsHandler(hub)
	serverA, connA := NewTestWsServer(t, handler)
	serverB, connB := NewTestWsServer(t, handler)
	t.Cleanup(func() {
		_ = connA.Close()
		_ = connB.Close()
		serverA.Close()
		serverB.Close()
	})
	clientA := newCorrelatedClient(t, connA)
	clientB := newCorrelatedClient(t, connB)

	ready := func(client *correlatedClient, replyID string) {
		SendMessage(t, client.conn, []byte(`{"type":"loadMCPStatus","payload":{},"id":"`+replyID+`"}`))
		frame := client.expectFrame(t, ws.MCPStatus)
		if frame["replyTo"] != replyID {
			t.Fatalf("ready replyTo = %v, want %q", frame["replyTo"], replyID)
		}
	}
	ready(clientA, "ready-a")
	ready(clientB, "ready-b")
	return clientA, clientB
}

func TestCorrelatedRequestRepliesOnlyToRequester(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnLoadMetrics(func(interface{}) (interface{}, error) {
		return map[string]interface{}{"deviceId": "lamp"}, nil
	})

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"loadMetrics","payload":{"id":"lamp"},"id":"req-metrics-1"}`))

	reply := requester.expectFrame(t, ws.Metrics)
	if reply["replyTo"] != "req-metrics-1" {
		t.Fatalf("replyTo = %v, want req-metrics-1", reply["replyTo"])
	}
	observer.expectNoFrame(t, 300*time.Millisecond)

	// The observer's socket stays healthy: an unrelated state broadcast still arrives.
	if err := hub.Broadcast(ws.DeviceUpdated, map[string]interface{}{"id": "lamp"}); err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	observer.expectFrame(t, ws.DeviceUpdated)
}

func TestLoadSystemHealthRepliesOnlyToRequester(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnLoadSystemHealth(func() (interface{}, error) {
		return map[string]interface{}{"status": "ok", "version": "test"}, nil
	})

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"loadSystemHealth","payload":{},"id":"req-health-1"}`))

	reply := requester.expectFrame(t, ws.SystemHealth)
	if reply["replyTo"] != "req-health-1" {
		t.Fatalf("replyTo = %v, want req-health-1", reply["replyTo"])
	}
	observer.expectNoFrame(t, 300*time.Millisecond)
}

func TestUncorrelatedRequestKeepsBroadcastReply(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnLoadMetrics(func(interface{}) (interface{}, error) {
		return map[string]interface{}{"deviceId": "lamp"}, nil
	})

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"loadMetrics","payload":{"id":"lamp"}}`))

	for name, client := range map[string]*correlatedClient{"requester": requester, "observer": observer} {
		frame := client.expectFrame(t, ws.Metrics)
		if _, present := frame["replyTo"]; present {
			t.Fatalf("%s received replyTo on a legacy broadcast: %v", name, frame["replyTo"])
		}
	}
}

func TestCorrelatedFailureRepliesOnlyToRequester(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnDeviceRemove(func(interface{}) error { return errors.New("device not found") })

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"deviceRemove","payload":{"id":"missing"},"id":"req-remove-1"}`))

	reply := requester.expectFrame(t, ws.OperationFailed)
	if reply["replyTo"] != "req-remove-1" || reply["payload"] != "device not found" {
		t.Fatalf("unexpected failure frame: %v", reply)
	}
	observer.expectNoFrame(t, 300*time.Millisecond)
}

func TestCorrelatedMetricsErrorRepliesToRequester(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnLoadMetrics(func(interface{}) (interface{}, error) {
		return nil, errors.New("LoadDeviceMetricsRequest failed. Device missing not found")
	})

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"loadMetrics","payload":{"id":"missing"},"id":"req-metrics-error"}`))

	reply := requester.expectFrame(t, ws.OperationFailed)
	if reply["replyTo"] != "req-metrics-error" {
		t.Fatalf("replyTo = %v, want req-metrics-error", reply["replyTo"])
	}
	if reply["payload"] != "LoadDeviceMetricsRequest failed. Device missing not found" {
		t.Fatalf("unexpected failure payload: %v", reply["payload"])
	}
	observer.expectNoFrame(t, 300*time.Millisecond)
}

func TestCorrelatedStateResultStaysBroadcast(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnDeleteAutomation(func(interface{}) (interface{}, error) {
		return []map[string]interface{}{{"id": "a1"}}, nil
	})

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"deleteAutomation","payload":{"id":"a1"},"id":"req-delete-1"}`))

	for name, client := range map[string]*correlatedClient{"requester": requester, "observer": observer} {
		frame := client.expectFrame(t, ws.Automations)
		if _, present := frame["replyTo"]; present {
			t.Fatalf("%s received a targeted reply for shared state: %v", name, frame["replyTo"])
		}
	}
}

func TestInvalidRequestIDFallsBackToBroadcast(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnLoadMetrics(func(interface{}) (interface{}, error) { return map[string]interface{}{"ok": true}, nil })

	requester, observer := newCorrelatedClients(t, hub)
	SendMessage(t, requester.conn, []byte(`{"type":"loadMetrics","payload":{},"id":"req\u0000bad"}`))

	for name, client := range map[string]*correlatedClient{"requester": requester, "observer": observer} {
		frame := client.expectFrame(t, ws.Metrics)
		if _, present := frame["replyTo"]; present {
			t.Fatalf("%s received an echoed invalid id: %v", name, frame["replyTo"])
		}
	}
}

func TestCorrelatedSettingsSaveTargetsRequester(t *testing.T) {
	hub := ws.NewWsHub()
	hub.Start()
	t.Cleanup(func() { _ = hub.Close() })
	hub.OnSaveDeviceConfigOverride(func(interface{}) error { return nil })

	requester, observer := newCorrelatedClients(t, hub)
	saveToken := "00000000-0000-0000-0000-000000000001"
	SendMessage(t, requester.conn, []byte(`{"type":"saveDeviceConfigOverride","payload":{"id":"lamp","requestId":"`+saveToken+`"},"id":"req-save-1"}`))

	reply := requester.expectFrame(t, ws.DeviceConfigSaveResult)
	if reply["replyTo"] != "req-save-1" {
		t.Fatalf("replyTo = %v, want req-save-1", reply["replyTo"])
	}
	result, ok := reply["payload"].(map[string]interface{})
	if !ok || result["requestId"] != saveToken || result["success"] != true {
		t.Fatalf("unexpected settings result: %v", reply["payload"])
	}
	observer.expectNoFrame(t, 300*time.Millisecond)
}

func TestAutomationHistoryEvents(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()
	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)
	t.Cleanup(func() {
		_ = wsConn.Close()
		s.Close()
		_ = wsHub.Close()
	})

	wsHub.OnLoadAutomationHistory(func(p interface{}) (interface{}, error) {
		if p.(map[string]interface{})["automationId"] != "a" {
			return nil, errors.New("wrong id")
		}
		return map[string]interface{}{"automationId": "a", "records": []interface{}{}}, nil
	})
	SendMessage(t, wsConn, []byte(`{"type":"loadAutomationHistory","payload":{"automationId":"a"}}`))
	_, raw, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var event ws.EventMessage
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.AutomationHistory {
		t.Fatalf("event = %s, want %s", event.Type, ws.AutomationHistory)
	}
	if event.Payload.(map[string]interface{})["automationId"] != "a" {
		t.Fatalf("payload = %+v", event.Payload)
	}

	wsHub.OnClearAutomationHistory(func(p interface{}) (interface{}, error) {
		return map[string]interface{}{"automationId": "a", "records": []interface{}{}, "cleared": true}, nil
	})
	SendMessage(t, wsConn, []byte(`{"type":"clearAutomationHistory","payload":{"automationId":"a"}}`))
	_, raw, err = wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.AutomationHistory {
		t.Fatalf("clear event = %s", event.Type)
	}
	if event.Payload.(map[string]interface{})["automationId"] != "a" {
		t.Fatalf("clear payload = %+v", event.Payload)
	}

	wsHub.OnRetargetAutomation(func(p interface{}) (interface{}, error) {
		return []map[string]interface{}{{"id": "target", "status": "ready"}}, nil
	})
	SendMessage(t, wsConn, []byte(`{"type":"retargetAutomation","payload":{"fromId":"old","automation":{"id":"target"}}}`))
	_, raw, err = wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.Automations {
		t.Fatalf("retarget event = %s, want %s", event.Type, ws.Automations)
	}
}

func TestAutomationHistoryErrorReplies(t *testing.T) {
	wsHub := ws.NewWsHub()
	wsHub.Start()
	h := api.NewWsHandler(wsHub)
	s, wsConn := NewTestWsServer(t, h)
	t.Cleanup(func() {
		_ = wsConn.Close()
		s.Close()
		_ = wsHub.Close()
	})

	wsHub.OnLoadAutomationHistory(func(interface{}) (interface{}, error) {
		return nil, errors.New("history unavailable")
	})
	SendMessage(t, wsConn, []byte(`{"type":"loadAutomationHistory","payload":{"automationId":"a"}}`))
	_, raw, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var event ws.EventMessage
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.OperationFailed || event.Payload != "history unavailable" {
		t.Fatalf("history error = %s %+v", event.Type, event.Payload)
	}

	wsHub.OnRetargetAutomation(func(interface{}) (interface{}, error) {
		return nil, errors.New("target occupied")
	})
	SendMessage(t, wsConn, []byte(`{"type":"retargetAutomation","payload":{"fromId":"old","automation":{"id":"target"}}}`))
	_, raw, err = wsConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Type != ws.OperationFailed || event.Payload != "target occupied" {
		t.Fatalf("retarget error = %s %+v", event.Type, event.Payload)
	}
}
