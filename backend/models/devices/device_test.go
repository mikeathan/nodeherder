package devices_test

import (
	"encoding/json"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestEntityDataConcurrentAccess(t *testing.T) {
	data := devices.NewEntityData(float64(0), "brightness")
	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 1000; i++ {
				switch worker {
				case 0:
					if i%2 == 0 {
						data.SetValue(float64(i))
					} else {
						data.SetValue("ON")
					}
				case 1:
					wire := "42"
					if i%2 == 0 {
						wire = "true"
					}
					if err := data.UnmarshalJSON([]byte(wire)); err != nil {
						t.Error(err)
					}
				case 2:
					switch data.Value().(type) {
					case float64, string, bool:
					default:
						t.Error("unexpected value type")
					}
					data.ValuesMatch(float64(42))
				case 3:
					encoded, err := json.Marshal(data)
					if err != nil {
						t.Error(err)
						continue
					}
					var value any
					if err := json.Unmarshal(encoded, &value); err != nil {
						t.Errorf("invalid JSON: %s (%v)", encoded, err)
						continue
					}
					switch value := value.(type) {
					case float64:
						if value < 0 || value > 999 {
							t.Errorf("invalid numeric value: %v", value)
						}
					case string:
						if value != "ON" {
							t.Errorf("invalid string: %q", value)
						}
					case bool:
						if !value {
							t.Error("invalid boolean")
						}
					default:
						t.Errorf("unexpected JSON type: %T", value)
					}
				}
			}
		}(worker)
	}
	close(start)
	wg.Wait()
}

func TestEntityDataJSONAndComparisonCompatibility(t *testing.T) {
	var zero devices.EntityData
	if zero.Value() != nil {
		t.Fatal("zero value should contain nil")
	}
	for _, tc := range []struct {
		value any
		wire  string
	}{
		{nil, "null"}, {true, "true"}, {"ON", `"ON"`}, {float64(12.5), "12.5"},
		{map[string]any{"x": float64(1)}, `{"x":1}`},
	} {
		zero.SetValue(tc.value)
		encoded, err := json.Marshal(&zero)
		if err != nil || string(encoded) != tc.wire {
			t.Fatalf("JSON = %s (%v), want %s", encoded, err, tc.wire)
		}
		decoded := devices.NewEntityData(nil, "state")
		if err := json.Unmarshal(encoded, decoded); err != nil || !reflect.DeepEqual(decoded.Value(), tc.value) {
			t.Fatalf("round trip = %v (%v), want %v", decoded.Value(), err, tc.value)
		}
	}
	zero.SetValue("retained")
	if err := zero.UnmarshalJSON([]byte("{")); err == nil || zero.Value() != "retained" {
		t.Fatal("invalid JSON changed existing state or succeeded")
	}
	state := devices.NewEntityData("ON", "state")
	if !state.ValuesMatch(true) || state.ValuesMatch(false) {
		t.Fatal("state boolean comparison changed")
	}
	state.SetValue(float64(5))
	if !state.ValuesMatch(float64(5)) {
		t.Fatal("numeric equality changed")
	}
	state.SetValue("ON")
	wire, err := json.Marshal(struct {
		Data *devices.EntityData `json:"data"`
	}{state})
	if err != nil || string(wire) != `{"data":"ON"}` {
		t.Fatalf("nested entity wire shape = %s (%v)", wire, err)
	}
	state.SetValue(func() {})
	if _, err := json.Marshal(state); err == nil {
		t.Fatal("unsupported JSON value unexpectedly succeeded")
	}
	state.SetValue("after encoding error") // encoder errors must not retain the lock
}

type entityReentrantEncoder struct{ data *devices.EntityData }

func (e entityReentrantEncoder) MarshalJSON() ([]byte, error) {
	e.data.SetValue("replacement")
	return []byte(`"encoded"`), nil
}

func TestEntityDataEncoderCanReenter(t *testing.T) {
	data := devices.NewEntityData(nil, "custom")
	data.SetValue(entityReentrantEncoder{data})
	encoded, err := json.Marshal(data)
	if err != nil || string(encoded) != `"encoded"` || data.Value() != "replacement" {
		t.Fatalf("reentrant encoding = %s (%v), value %v", encoded, err, data.Value())
	}
}

func TestEntity_IsEventValue(t *testing.T) {
	tests := []struct {
		name      string
		entity    *devices.Entity
		newValue  any
		wantEvent bool
	}{
		{
			name: "Whitelist property 'action' is always an event",
			entity: &devices.Entity{
				Name: "action",
				Type: bridge.EnumDataType,
			},
			newValue:  "single",
			wantEvent: true,
		},
		{
			name: "Whitelist property 'click' is always an event",
			entity: &devices.Entity{
				Name: "click",
				Type: bridge.EnumDataType,
			},
			newValue:  "double",
			wantEvent: true,
		},
		{
			name: "Schema-defined toggle (string match)",
			entity: &devices.Entity{
				Name: "state",
				Type: bridge.BinaryDataType,
				Values: map[string]any{
					"toggle": "TOGGLE",
				},
			},
			newValue:  "TOGGLE",
			wantEvent: true,
		},
		{
			name: "Schema-defined toggle (case insensitive match)",
			entity: &devices.Entity{
				Name: "state",
				Type: bridge.BinaryDataType,
				Values: map[string]any{
					"toggle": "TOGGLE",
				},
			},
			newValue:  "toggle",
			wantEvent: true,
		},
		{
			name: "Schema-defined toggle (type mismatch string vs float64 fallback match)",
			entity: &devices.Entity{
				Name: "brightness",
				Type: bridge.NumericDataType,
				Values: map[string]any{
					"toggle": 1.0,
				},
			},
			newValue:  "1",
			wantEvent: true,
		},
		{
			name: "Legacy toggle command fallback (no schema definition)",
			entity: &devices.Entity{
				Name:   "state",
				Type:   bridge.BinaryDataType,
				Values: map[string]any{},
			},
			newValue:  "TOGGLE",
			wantEvent: true,
		},
		{
			name: "Legacy toggle command fallback case insensitive",
			entity: &devices.Entity{
				Name:   "state",
				Type:   bridge.BinaryDataType,
				Values: map[string]any{},
			},
			newValue:  "toggle",
			wantEvent: true,
		},
		{
			name: "Standard state update (not an event)",
			entity: &devices.Entity{
				Name: "state",
				Type: bridge.BinaryDataType,
				Values: map[string]any{
					"on":  "ON",
					"off": "OFF",
				},
			},
			newValue:  "ON",
			wantEvent: false,
		},
		{
			name: "Standard numeric update (not an event)",
			entity: &devices.Entity{
				Name: "brightness",
				Type: bridge.NumericDataType,
			},
			newValue:  128.0,
			wantEvent: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.entity.IsEventValue(tt.newValue); got != tt.wantEvent {
				t.Errorf("Entity.IsEventValue() = %v, want %v", got, tt.wantEvent)
			}
		})
	}
}

func TestExpectedReportDoesNotConfirmState(t *testing.T) {
	data := devices.NewEntityData(float64(10), "brightness")
	now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	data.ExpectReportUntil(now.Add(5 * time.Second))
	if data.Value() != float64(10) {
		t.Fatal("request changed confirmed state")
	}
	if !data.ConsumeExpectedReport(now) || data.ConsumeExpectedReport(now) {
		t.Fatal("interest not consumed exactly once")
	}
	data.ExpectReportUntil(now)
	if data.ConsumeExpectedReport(now) {
		t.Fatal("interest must expire at boundary")
	}
}

func TestLastSeenFrom(t *testing.T) {
	before := time.Now().Truncate(time.Second)

	for _, tc := range []struct {
		name    string
		payload map[string]interface{}
		want    string
	}{
		{
			name:    "payload stamp is preserved verbatim",
			payload: map[string]interface{}{"last_seen": "2023-07-20T19:48:35+01:00"},
			want:    "2023-07-20T19:48:35+01:00",
		},
		{
			name:    "non-string stamp falls back",
			payload: map[string]interface{}{"last_seen": 42},
		},
		{
			name:    "missing stamp falls back",
			payload: map[string]interface{}{"temperature": 19.0},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := devices.LastSeenFrom(tc.payload)
			if tc.want != "" {
				if got != tc.want {
					t.Fatalf("want %s got %s", tc.want, got)
				}
				return
			}

			// The fallback is second-precision RFC3339, so it must parse and land
			// between the moment before the call and now.
			parsed, err := time.Parse(time.RFC3339, got)
			if err != nil {
				t.Fatalf("fallback %q is not RFC3339: %v", got, err)
			}
			if parsed.Before(before) {
				t.Fatalf("fallback %s predates the call", got)
			}
			if parsed.After(time.Now()) {
				t.Fatalf("fallback %s is in the future", got)
			}
		})
	}
}

func TestTargetDistanceClassification(t *testing.T) {
	entity, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Property: "target_distance", Type: bridge.NumericDataType,
		Access: devices.StateBridgeAccessMode, Category: bridge.DiagnosticCategory, Unit: "m",
	}, 1.71)
	if err != nil {
		t.Fatal(err)
	}
	if entity.Category != bridge.MeasurementCategory || entity.Data.Value() != 1.71 {
		t.Fatalf("distance category/value = %s/%v", entity.Category, entity.Data.Value())
	}
}

func TestStoredMeasurementCategoryNormalization(t *testing.T) {
	for _, tc := range []struct{ name, category, want string }{
		{"target_distance", bridge.DiagnosticCategory, bridge.MeasurementCategory},
		{"target_distance", bridge.MeasurementCategory, bridge.MeasurementCategory},
		{"linkquality", bridge.DiagnosticCategory, bridge.DiagnosticCategory},
		{"unknown_reading", bridge.DiagnosticCategory, bridge.DiagnosticCategory},
		{"target_distance", bridge.ConfigCategory, bridge.ConfigCategory},
	} {
		t.Run(tc.name+"/"+tc.category, func(t *testing.T) {
			original := devices.NewEntity(tc.name)
			original.Category, original.Unit, original.AccessMode = tc.category, "m", bridge.ReadAccessMode
			original.Data.SetValue(1.71)
			encoded, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			var loaded devices.Entity
			if err := json.Unmarshal(encoded, &loaded); err != nil {
				t.Fatal(err)
			}
			if loaded.Category != tc.want || loaded.Unit != "m" || loaded.AccessMode != bridge.ReadAccessMode || loaded.Data.Value() != 1.71 {
				t.Fatalf("loaded entity lost category or reading metadata: %+v", loaded)
			}
			encoded, err = json.Marshal(&loaded)
			if err != nil {
				t.Fatal(err)
			}
			var again devices.Entity
			if err := json.Unmarshal(encoded, &again); err != nil {
				t.Fatal(err)
			}
			if again.Category != tc.want {
				t.Fatal("category normalization is not stable")
			}
		})
	}
}

func TestDevicePublicMetadataJSONCompatibility(t *testing.T) {
	var legacy devices.Device
	if err := json.Unmarshal([]byte(`{"id":"legacy","friendly_name":"Old","exposes":{}}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Properties != nil {
		t.Fatal("legacy record invented metadata")
	}
	device := devices.NewDevice("provider")
	device.Provider = "esphome"
	device.Properties["model"] = "Radar"
	wire, err := json.Marshal(device)
	if err != nil {
		t.Fatal(err)
	}
	var restored devices.Device
	if err := json.Unmarshal(wire, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Properties["model"] != "Radar" || restored.Provider != "esphome" {
		t.Fatal("metadata lost in persisted JSON")
	}
}

func TestDeviceConcurrentMarshalAndMetadataUpdates(t *testing.T) {
	device := devices.NewDevice("concurrent")
	device.SetFriendlyName("initial")
	device.SetDescription("initial")
	device.SetPowerSource("mains")
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 200; i++ {
			device.SetFriendlyName("rename")
			device.SetDescription("changed")
			device.SetPowerSource("battery")
			device.GetFriendlyName()
			device.GetDescription()
			device.GetPowerSource()
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 200; i++ {
			encoded, err := json.Marshal(device)
			if err != nil {
				t.Error(err)
				return
			}
			var value map[string]any
			if err := json.Unmarshal(encoded, &value); err != nil {
				t.Errorf("invalid JSON: %s (%v)", encoded, err)
				return
			}
		}
	}()
	close(start)
	wg.Wait()
}

func TestDeviceReconcileExposesPreservesValuesByName(t *testing.T) {
	device := devices.NewDevice("0x1")
	old, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "temperature", Property: "temperature",
	}, 21.5)
	if err != nil {
		t.Fatalf("create old expose: %v", err)
	}
	removed, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "humidity", Property: "humidity",
	}, 40.0)
	if err != nil {
		t.Fatalf("create removed expose: %v", err)
	}
	device.Exposes["temperature"] = old
	device.Exposes["humidity"] = removed

	freshTemp, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "temperature", Property: "temperature", Unit: "\u00b0F",
	}, nil)
	if err != nil {
		t.Fatalf("create fresh expose: %v", err)
	}
	freshPower, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "power", Property: "power",
	}, 3.0)
	if err != nil {
		t.Fatalf("create new expose: %v", err)
	}

	device.ReconcileExposes(map[string]*devices.Entity{
		"temperature": freshTemp,
		"power":       freshPower,
	})

	temperature, ok := device.GetExpose("temperature")
	if !ok {
		t.Fatal("retained expose missing after reconcile")
	}
	if got := temperature.GetData(); got != 21.5 {
		t.Fatalf("retained expose value = %v, want preserved 21.5", got)
	}
	if temperature.Unit != "\u00b0F" {
		t.Fatalf("retained expose unit = %q, want fresh schema unit", temperature.Unit)
	}
	if _, ok := device.GetExpose("humidity"); ok {
		t.Fatal("removed expose should be dropped by reconcile")
	}
	if power, ok := device.GetExpose("power"); !ok || power.GetData() != 3.0 {
		t.Fatalf("new expose = %+v, want present with its own value", power)
	}

	device.ReconcileExposes(nil)
	if _, ok := device.GetExpose("temperature"); !ok {
		t.Fatal("empty reconcile must leave the schema untouched")
	}
}

func TestDeviceReconcileExposesConcurrentWithReads(t *testing.T) {
	device := devices.NewDevice("0x1")
	entity, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "temperature", Property: "temperature",
	}, 21.5)
	if err != nil {
		t.Fatal(err)
	}
	device.Exposes["temperature"] = entity

	var wg sync.WaitGroup
	start := make(chan struct{})
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 200; i++ {
				if expose, ok := device.GetExpose("temperature"); ok {
					expose.Data.SetValue(21.5)
				}
				_ = device.ExposeNames()
				_ = device.ExposesSnapshot()
				_ = device.ExposeCount()
				if _, err := json.Marshal(device); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 200; i++ {
			fresh, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
				Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "temperature", Property: "temperature",
			}, nil)
			if err != nil {
				t.Error(err)
				return
			}
			device.ReconcileExposes(map[string]*devices.Entity{"temperature": fresh})
		}
	}()
	close(start)
	wg.Wait()
}

func TestDeviceReconcileExposesTypeChangeDropsValue(t *testing.T) {
	device := devices.NewDevice("0x1")
	old, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "state", Property: "state",
	}, 21.5)
	if err != nil {
		t.Fatal(err)
	}
	device.Exposes["state"] = old

	fresh, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "enum", Access: devices.ReadBridgeAccessMode, Name: "state", Property: "state",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	device.ReconcileExposes(map[string]*devices.Entity{"state": fresh})

	expose, ok := device.GetExpose("state")
	if !ok {
		t.Fatal("state expose missing after reconcile")
	}
	if got := expose.GetData(); got != nil {
		t.Fatalf("type-changed expose value = %v, want nil (not carried across types)", got)
	}
}

func TestDeviceBatteryPercentPrecedenceAndValidation(t *testing.T) {
	newDevice := func(values map[string]any) *devices.Device {
		device := devices.NewDevice("battery-fixture")
		for name, value := range values {
			entity := devices.NewEntity(name)
			entity.Data.SetValue(value)
			device.Exposes[name] = entity
		}
		return device
	}
	cases := []struct {
		name   string
		device *devices.Device
		want   float64
		wantOK bool
	}{
		{"battery preferred", newDevice(map[string]any{"battery": float64(18), "battpercentage": float64(42)}), 18, true},
		{"battpercentage fallback", newDevice(map[string]any{"battpercentage": int(77)}), 77, true},
		{"zero is valid", newDevice(map[string]any{"battery": float64(0)}), 0, true},
		{"hundred is valid", newDevice(map[string]any{"battery": float64(100)}), 100, true},
		{"invalid battery falls back", newDevice(map[string]any{"battery": "low", "battpercentage": float32(21.5)}), 21.5, true},
		{"out of range ignored", newDevice(map[string]any{"battery": float64(150), "battpercentage": float64(-1)}), 0, false},
		{"missing", newDevice(nil), 0, false},
		{"nil device", nil, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.device.BatteryPercent()
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("BatteryPercent() = %v, %t; want %v, %t", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
