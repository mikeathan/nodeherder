package storage_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	metricsstorage "node-herder/internal/metrics/storage"
	"node-herder/mocks"
	"node-herder/models/devices"
	utils_test "node-herder/testing"
	"node-herder/utils"
	utilsstorage "node-herder/utils/storage"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	berrors "go.etcd.io/bbolt/errors"
)

func TestGenerateMockMetrics(t *testing.T) {
	t.Skip("NOTE: used for generating mock data")
	now := time.Now()

	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	id := "0x0000000000000013"
	timestamps := utils_test.CreateDateTimeTimestamps(2, 24, 1)
	values := utils_test.CreateBinaryBooleanValues(len(timestamps))
	from := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	mockClock := mocks.NewMockClock(func() time.Time {
		return time.Now()
	})
	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	var devices map[string]*devices.Device = make(map[string]*devices.Device)

	deviceName := fmt.Sprintf("device %v", 0)

	fmt.Println("total timestamps: ", len(timestamps))
	dev := createMockDevice(id, deviceName, 1, "binary", time.Now(), nil)
	for tIdx, timestamp := range timestamps {

		dev = createMockDevice(id, deviceName, 1, "binary", timestamp, values[tIdx])
		payload := utils_test.Payload(dev)

		mockClock.SetMockTime(timestamp)

		err = repo.Store(dev.Id, payload)
		if err != nil {
			t.Error("failed to store metrics ", err.Error())
		}
		devices[dev.Id] = dev
	}

	result, err := repo.ViewDeviceTimeRange(dev, from, to)
	if err != nil {
		t.Error("failed to query metrics: ", err.Error())
	}

	//assertDeviceEvents(dev, result, timestamps, values, t)
	bytes, _ := json.Marshal(result)
	fmt.Println(string(bytes))
}

func TestNewVersionSingleExposeValueUpdatesDeviceTimeRangeMetrics(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}
	now := time.Now()

	timestamps := utils_test.CreateFullDateTimeTimestamps(1, 24, 1)
	values := utils_test.CreateFloatValues(24)
	from := time.Date(now.Year(), now.Month(), now.Day()-2, 15, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.UTC)

	exposeNames := []string{"temperature", "humidity", "presence", "power", "voltage", "current"}

	id := "x0001"
	deviceName := "device_1"
	dev := createMockDeviceWithExposes(id, deviceName, exposeNames, "numeric", now, nil)

	exposeIdx := 0

	// fire data changes one by one
	for tIdx, timestamp := range timestamps {

		exposeName := exposeNames[exposeIdx]
		exposeIdx++

		payload := map[string]any{exposeName: values[tIdx]}
		mockClock.SetMockTime(timestamp)

		if exposeIdx >= len(exposeNames) {
			exposeIdx = 0
		}

		err = repo.Store(dev.Id, payload)
		if err != nil {
			t.Error("failed to store metrics ", err.Error())
		}
	}

	result, err := repo.ViewDeviceTimeRange(dev, from, to)
	if err != nil {
		t.Error("failed to query metrics: ", err.Error())
	}

	utils_test.AssertDeviceAnyDataTypeEvents(dev, result, timestamps, values, t)
}

func TestViewDeviceTimeRangeSkipsUnsupportedExposes(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	now := time.Now().UTC()
	from := now.Add(-1 * time.Minute)
	to := now.Add(1 * time.Minute)

	dev := createMockDeviceWithExposes("dev_unknown", "device_unknown", []string{"power"}, "numeric", now, nil)
	unsupported := devices.NewEntity("socket_state")
	unsupported.Type = "unsupported_type"
	unsupported.Data.SetValue(map[string]any{"state": "ON"})
	dev.Exposes["socket_state"] = unsupported

	mockClock.SetMockTime(now)
	err = repo.Store(dev.Id, map[string]any{
		"power":        float64(12.3),
		"socket_state": map[string]any{"state": "ON"},
	})
	if err != nil {
		t.Fatalf("failed to store metrics: %v", err)
	}

	result, err := repo.ViewDeviceTimeRange(dev, from, to)
	if err != nil {
		t.Fatalf("failed to query metrics: %v", err)
	}
	if len(result.Exposes) != 1 {
		t.Fatalf("expected 1 expose, got %d", len(result.Exposes))
	}
	if result.Exposes[0].GetType() != "numeric" {
		t.Fatalf("expected numeric expose, got %s", result.Exposes[0].GetType())
	}
	assertExposeDataCount(t, result.Exposes[0], 1)
}

func TestSingleExposeValueUpdatesDeviceTimeRangeMetrics(t *testing.T) {

	now := time.Now()

	tempfile := utils_test.Tempfile()

	defer os.Remove(tempfile)

	id := "x0000"
	timestamps := utils_test.CreateFullDateTimeTimestamps(1, 24, 1)
	values := utils_test.CreateFloatValues(24)
	from := time.Date(now.Year(), now.Month(), now.Day()-2, 15, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.UTC)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	var devices map[string]*devices.Device = make(map[string]*devices.Device)

	deviceName := fmt.Sprintf("device %v", 1)

	fmt.Println("total timestamps: ", len(timestamps))

	exposeNames := []string{"temperature", "humidity", "presence", "power", "voltage", "current"}

	dev := createMockDeviceWithExposes(id, deviceName, exposeNames, "numeric", now, nil)

	exposeIdx := 0

	// fire data changes one by one
	for tIdx, timestamp := range timestamps {

		exposeName := exposeNames[exposeIdx]
		exposeIdx++

		payload := map[string]any{exposeName: values[tIdx]}
		mockClock.SetMockTime(timestamp)

		if exposeIdx >= len(exposeNames) {
			exposeIdx = 0
		}
		err = repo.Store(dev.Id, payload)
		if err != nil {
			t.Error("failed to store metrics ", err.Error())
		}
		devices[dev.Id] = dev
	}

	result, err := repo.ViewDeviceTimeRange(dev, from, to)
	if err != nil {
		t.Error("failed to query metrics: ", err.Error())
	}

	utils_test.AssertDeviceAnyDataTypeEvents(dev, result, timestamps, values, t)

}

func TestMultipleDeviceTimeRangeMetrics(t *testing.T) {

	now := time.Now()
	tempfile := utils_test.Tempfile()

	defer os.Remove(tempfile)

	testCases := []struct {
		id         string
		timestamps []time.Time
		values     []float32
		from       time.Time
		to         time.Time
	}{
		{id: "x0000",
			timestamps: utils_test.CreateDateTimeTimestamps(1, 24, 1), // 24 events
			values:     utils_test.CreateFloatValues(24),
			from:       time.Date(now.Year(), now.Month(), now.Day(), 15, 0, 0, 0, time.UTC),
			to:         time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, time.UTC)},
	}

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	var devices map[string]*devices.Device = make(map[string]*devices.Device)
	for i, test := range testCases {
		fmt.Println(len(test.timestamps))

		deviceName := fmt.Sprintf("device %v", i)

		fmt.Println("total timestamps: ", len(test.timestamps))
		for tIdx, timestamp := range test.timestamps {

			dev := createMockDevice(test.id, deviceName, 2, "numeric", timestamp, test.values[tIdx])
			payload := utils_test.Payload(dev)

			mockClock.SetMockTime(timestamp)

			err = repo.Store(dev.Id, payload)
			if err != nil {
				t.Error("failed to store metrics ", err.Error())
			}
			devices[dev.Id] = dev
		}
	}

	for _, test := range testCases {
		dev := devices[test.id]

		result, err := repo.ViewDeviceTimeRange(dev, test.from, test.to)
		if err != nil {
			t.Error("failed to query metrics: ", err.Error())
		}

		utils_test.AssertDeviceAnyDataTypeEvents(dev, result, test.timestamps, test.values, t)
	}
}

func TestMetricsPruning(t *testing.T) {

	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	testCases := []struct {
		id         string
		timestamps []time.Time
		values     []float32
	}{
		{id: "x0000",
			timestamps: utils_test.CreateDateTimeTimestamps(2, 24, 1),
			values:     utils_test.CreateFloatValues(48),
		},
		{id: "x0001",
			timestamps: utils_test.CreateDateTimeTimestamps(10, 5, 1),
			values:     utils_test.CreateFloatValues(50),
		},
		{id: "x0002",
			timestamps: utils_test.CreateDateTimeTimestamps(20, 2, 1),
			values:     utils_test.CreateFloatValues(40),
		},
	}

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	var devices map[string]*devices.Device = make(map[string]*devices.Device)
	for i, test := range testCases {

		deviceName := fmt.Sprintf("device %v", i)
		for tIdx, timestamp := range test.timestamps {

			dev := createMockDevice(test.id, deviceName, 2, "numeric", timestamp, test.values[tIdx])
			payload := utils_test.Payload(dev)

			mockClock.SetMockTime(timestamp)

			err = repo.Store(dev.Id, payload)
			if err != nil {
				t.Error("failed to store metrics ", err.Error())
			}

			devices[dev.Id] = dev
		}
	}

	time.Sleep(time.Millisecond * 500)

	// reset clock. we reset it earlier so we can store the mocked timestamp in the repo
	// reset back with now() time for pruning to work
	now := time.Now().UTC()
	mockClock.SetMockTime(now)

	// assert data has been pruned
	repo.Prune(time.Hour * 24)

	time.Sleep(time.Millisecond * 500)

	// assert deletion
	for _, test := range testCases {

		from := time.Date(now.Year(), now.Month(), now.Day()-2, 0, 0, 0, 0, time.UTC)
		to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

		dev := devices[test.id]
		result, err := repo.ViewDeviceTimeRange(dev, from, to)
		if err != nil {
			t.Errorf("failed to query metrics for device %v error:%v ", test.id, err.Error())
		}

		for _, expose := range result.Exposes {
			eventResult := domain.ToNumericExposeResults(expose)
			for _, event := range eventResult.Data {
				timestamp := time.UnixMilli(event.X).UTC()

				// assert for any events that are older than 24 hours
				if now.Sub(timestamp) > time.Hour*24 {
					t.Errorf("failed to prune device %v event", test.id)
				}
			}
		}
	}
}

func TestDeviceTimeRangeMetrics(t *testing.T) {

	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	timestamps := utils_test.CreateDateTimeTimestamps(1, 24, 1)
	values := utils_test.CreateFloatValues(24)
	var devices map[string]*devices.Device = make(map[string]*devices.Device)
	numDevices := 3

	for i := 0; i < numDevices; i++ {

		deviceId := fmt.Sprintf("x000%v", i)
		deviceName := fmt.Sprintf("device %v", i)

		fmt.Println("total timestamps: ", len(timestamps))
		for tIdx, timestamp := range timestamps {

			dev := createMockDevice(deviceId, deviceName, 2, "numeric", timestamp, values[tIdx])

			payload := utils_test.Payload(dev)
			mockClock.SetMockTime(timestamp)

			err = repo.Store(dev.Id, payload)
			if err != nil {
				t.Error("failed to store metrics ", err.Error())
			}
			devices[dev.Id] = dev
		}
	}

	// query and assert
	for i := 0; i < numDevices; i++ {
		deviceId := fmt.Sprintf("x000%v", i)

		dev := devices[deviceId]
		now := time.Now()

		from := time.Date(now.Year(), now.Month(), now.Day(), 15, 0, 0, 0, time.UTC)
		to := time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, time.UTC)

		result, err := repo.ViewDeviceTimeRange(dev, from, to)
		if err != nil {
			t.Error("failed to query metrics: ", err.Error())
		}

		utils_test.AssertDeviceAnyDataTypeEvents(dev, result, timestamps, values, t)
	}
}

func TestDeviceTimeRangeBinaryDataMetrics(t *testing.T) {

	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	now := time.Now()

	testCases := []struct {
		numEvents   []int
		from        time.Time
		to          time.Time
		wantResults int
	}{
		{numEvents: []int{1, 7, 1},
			from:        time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
			to:          time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, time.UTC),
			wantResults: 7}, // 0:00 through 6:00 inclusive = 7 events
		{numEvents: []int{1, 24, 10},
			from:        time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
			to:          time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, time.UTC),
			wantResults: 61}, // Events from 0:00 to 6:00 with 10 per hour
		{numEvents: []int{1, 24, 2},
			from:        time.Date(now.Year(), now.Month(), now.Day(), 15, 0, 0, 0, time.UTC),
			to:          time.Date(now.Year(), now.Month(), now.Day(), 80, 0, 0, 0, time.UTC),
			wantResults: 90},
	}

	for _, testCase := range testCases {
		eventsPerDay := testCase.numEvents[0]
		eventPerHour := testCase.numEvents[1]
		eventsPerMin := testCase.numEvents[2]
		timestamps := utils_test.CreateDateTimeTimestamps(eventsPerDay, eventPerHour, eventsPerMin)
		values := utils_test.CreateBinaryBooleanValues(eventsPerDay * eventPerHour * eventsPerMin)

		var devices map[string]*devices.Device = make(map[string]*devices.Device)

		deviceId := fmt.Sprintf("x000%v", 0)
		deviceName := fmt.Sprintf("device %v", 0)

		for tIdx, timestamp := range timestamps {
			value := values[tIdx]
			dev := createMockDevice(deviceId, deviceName, 1, "binary", timestamp, value)
			payload := utils_test.Payload(dev)
			mockClock.SetMockTime(timestamp)
			err = repo.Store(dev.Id, payload)
			if err != nil {
				t.Error("failed to store metrics ", err.Error())
			}
			devices[dev.Id] = dev
		}

		dev := devices[deviceId]

		result, err := repo.ViewDeviceTimeRange(dev, testCase.from, testCase.to)
		if err != nil {
			t.Error("failed to query metrics: ", err.Error())
		}

		for _, event := range result.Exposes {
			binaryEvent := domain.ToExposeBinaryEventsResult(event)

			if binaryEvent == nil {
				t.Errorf("invalid expose type want binary got %v: ", event.GetType())
				continue
			}

			if testCase.from != time.UnixMilli(binaryEvent.From).UTC() {
				t.Errorf("from time mismatch want %v got %v", testCase.from.UnixMilli(), binaryEvent.From)
			}
			if testCase.to != time.UnixMilli(binaryEvent.To).UTC() {
				t.Errorf("to time mismatch want %v got %v", testCase.to.UnixMilli(), binaryEvent.To)
			}

			fmt.Printf("Name: %v \n", binaryEvent.Name)
			fmt.Printf("From: %v \n", time.UnixMilli(binaryEvent.From))
			fmt.Printf("To: %v \n", time.UnixMilli(binaryEvent.To))

			if len(binaryEvent.Data) != testCase.wantResults {
				t.Errorf("number of data points mismatch want %v got %v", testCase.wantResults, len(binaryEvent.Data))
			}
			for _, v := range binaryEvent.Data {
				fmt.Printf("value: %v \n", v.Value)
				fmt.Printf("timestamp: %v \n", time.UnixMilli(v.Timestamp).UTC())
			}
		}

	}

	// TODO:
	// add a test case for when we have repeated events
	//values := []string{"on", "off", "on", "off", "on", "on", "off"}

}

func TestDeviceTimeRangeDataTypesMetrics(t *testing.T) {

	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	repo, mockClock, err := utils_test.CreateMetricsRepo(tempfile)
	if err != nil {
		t.Error("failed to initialise metrics repo: ", err.Error())
	}

	testCases := []struct {
		dataType string
		data     any
	}{
		{dataType: "numeric", data: utils_test.CreateFloatValues(24)},
		{dataType: "binary", data: utils_test.CreateBinaryBooleanValues(24)},
		{dataType: "enum", data: utils_test.CreateEnumValues(24)},
	}

	timestamps := utils_test.CreateDateTimeTimestamps(1, 24, 1)
	var devices map[string]*devices.Device = make(map[string]*devices.Device)

	for i, testCase := range testCases {
		values := testCase.data
		dataType := testCase.dataType

		deviceId := fmt.Sprintf("x000%v", i)
		deviceName := fmt.Sprintf("device %v", i)

		for tIdx, timestamp := range timestamps {
			var value any = 0
			switch dataType {
			case "numeric":
				v, _ := values.([]float32)
				value = v[tIdx]

			case "binary":
				if v, ok := values.([]string); ok {
					value = v[tIdx]
				} else if v, ok := values.([]bool); ok {
					value = v[tIdx]
				} else {
					t.Error("failed to create data type")
				}
			case "binaryBool":
				v, _ := values.([]bool)
				value = v[tIdx]

			case "enum":
				v, _ := values.([]string)
				value = v[tIdx]
			}

			// used dev.props['last_seen] previously but now using time.now in domain.Store
			// so i cant test timestamps
			dev := createMockDevice(deviceId, deviceName, 2, dataType, timestamp, value)
			payload := utils_test.Payload(dev)
			mockClock.SetMockTime(timestamp)
			err = repo.Store(dev.Id, payload)
			if err != nil {
				t.Error("failed to store metrics ", err.Error())
			}
			devices[dev.Id] = dev
		}
	}

	// query and assert
	for i, testCase := range testCases {
		values := testCase.data
		deviceId := fmt.Sprintf("x000%v", i)

		dev := devices[deviceId]
		now := time.Now()

		from := time.Date(now.Year(), now.Month(), now.Day(), 15, 0, 0, 0, time.UTC)
		to := time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, time.UTC)

		result, err := repo.ViewDeviceTimeRange(dev, from, to)
		if err != nil {
			t.Error("failed to query metrics: ", err.Error())
		}

		utils_test.AssertDeviceAnyDataTypeEvents(dev, result, timestamps, values, t)
	}
}

func TestQueryDeviceFilters(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(tempfile, "metrics")
	if err != nil {
		t.Fatal(err)
	}

	mockClock := mocks.NewMockClock(func() time.Time {
		return time.Now().UTC()
	})

	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mockClock, 0*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	repo, ok := repoIface.(*metricsstorage.MetricsRepo)
	if !ok {
		t.Fatal("expected MetricsRepo implementation")
	}

	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	timestamps := []time.Time{
		base.Add(1 * time.Minute),
		base.Add(2 * time.Minute),
		base.Add(3 * time.Minute),
		base.Add(4 * time.Minute),
	}
	from := base
	to := base.Add(10 * time.Minute)

	storeExposeValues(t, repo, mockClock, "dev-numeric", "temperature", timestamps, []any{
		float32(1), float32(5), float32(10), float32(15),
	})
	storeExposeValues(t, repo, mockClock, "dev-binary", "presence", timestamps, []any{
		true, false, true, false,
	})
	storeExposeValues(t, repo, mockClock, "dev-enum", "mode", timestamps, []any{
		"ON", "OFF", "ON", "OFF",
	})

	now := time.Date(2024, time.January, 3, 12, 0, 0, 0, time.UTC)
	lookbackTimestamps := []time.Time{
		now.Add(-49 * time.Hour),
		now.Add(-26 * time.Hour),
		now.Add(-2 * time.Hour),
		now.Add(-30 * time.Minute),
		now.Add(-5 * time.Minute),
	}
	storeExposeValues(t, repo, mockClock, "dev-lookback", "temperature", lookbackTimestamps, []any{
		float32(1), float32(2), float32(3), float32(4), float32(5),
	})

	testCases := []struct {
		name        string
		deviceID    string
		exposeName  string
		exposeType  string
		filters     []domain.MetricFilter
		lookback    string
		now         time.Time
		wantExposes int
		wantData    int
	}{
		{
			name:        "numeric/no filters",
			deviceID:    "dev-numeric",
			exposeName:  "temperature",
			exposeType:  "numeric",
			wantExposes: 1,
			wantData:    4,
		},
		{
			name:       "numeric/range filters",
			deviceID:   "dev-numeric",
			exposeName: "temperature",
			exposeType: "numeric",
			filters: []domain.MetricFilter{
				{Op: domain.OpGreaterThan, Value: float64(3)},
				{Op: domain.OpLessThan, Value: float64(12)},
			},
			wantExposes: 1,
			wantData:    2,
		},
		{
			name:       "numeric/equals filter",
			deviceID:   "dev-numeric",
			exposeName: "temperature",
			exposeType: "numeric",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: float64(5)},
			},
			wantExposes: 1,
			wantData:    1,
		},
		{
			name:       "numeric/not equals filter",
			deviceID:   "dev-numeric",
			exposeName: "temperature",
			exposeType: "numeric",
			filters: []domain.MetricFilter{
				{Op: domain.OpNotEquals, Value: float64(10)},
			},
			wantExposes: 1,
			wantData:    3,
		},
		{
			name:       "numeric/invalid filter type",
			deviceID:   "dev-numeric",
			exposeName: "temperature",
			exposeType: "numeric",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: "5"},
			},
			wantExposes: 0,
			wantData:    0,
		},
		{
			name:       "binary/equals true",
			deviceID:   "dev-binary",
			exposeName: "presence",
			exposeType: "binary",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: true},
			},
			wantExposes: 1,
			wantData:    2,
		},
		{
			name:       "binary/not equals true",
			deviceID:   "dev-binary",
			exposeName: "presence",
			exposeType: "binary",
			filters: []domain.MetricFilter{
				{Op: domain.OpNotEquals, Value: true},
			},
			wantExposes: 1,
			wantData:    2,
		},
		{
			name:       "binary/invalid filter type",
			deviceID:   "dev-binary",
			exposeName: "presence",
			exposeType: "binary",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: "true"},
			},
			wantExposes: 0,
			wantData:    0,
		},
		{
			name:       "enum/not equals missing",
			deviceID:   "dev-enum",
			exposeName: "mode",
			exposeType: "enum",
			filters: []domain.MetricFilter{
				{Op: domain.OpNotEquals, Value: "MISSING"},
			},
			wantExposes: 1,
			wantData:    4,
		},
		{
			name:       "enum/equals ON",
			deviceID:   "dev-enum",
			exposeName: "mode",
			exposeType: "enum",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: "ON"},
			},
			wantExposes: 0,
			wantData:    0,
		},
		{
			name:       "enum/equals missing",
			deviceID:   "dev-enum",
			exposeName: "mode",
			exposeType: "enum",
			filters: []domain.MetricFilter{
				{Op: domain.OpEquals, Value: "MISSING"},
			},
			wantExposes: 0,
			wantData:    0,
		},
		{
			name:        "lookback minutes",
			deviceID:    "dev-lookback",
			exposeName:  "temperature",
			exposeType:  "numeric",
			lookback:    "30m",
			now:         now,
			wantExposes: 1,
			wantData:    2,
		},
		{
			name:        "lookback hours",
			deviceID:    "dev-lookback",
			exposeName:  "temperature",
			exposeType:  "numeric",
			lookback:    "2h",
			now:         now,
			wantExposes: 1,
			wantData:    3,
		},
		{
			name:        "lookback days",
			deviceID:    "dev-lookback",
			exposeName:  "temperature",
			exposeType:  "numeric",
			lookback:    "2d",
			now:         now,
			wantExposes: 1,
			wantData:    4,
		},
		{
			name:        "lookback invalid falls back to range",
			deviceID:    "dev-lookback",
			exposeName:  "temperature",
			exposeType:  "numeric",
			lookback:    "bad",
			now:         now,
			wantExposes: 0,
			wantData:    0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			collectors := makeCollectors(t, tc.exposeName, tc.exposeType, from, to)

			queryFrom := from
			queryTo := to
			if tc.lookback != "" {
				queryFrom, queryTo = query.ResolveTime(domain.TimeQuery{Lookback: tc.lookback}, tc.now)
				collectors = makeCollectors(t, tc.exposeName, tc.exposeType, queryFrom, queryTo)
			}

			result, err := repo.QueryDevice(tc.deviceID, queryFrom, queryTo, tc.filters, collectors)
			if err != nil {
				t.Fatalf("query failed: %v", err)
			}

			if len(result.Exposes) != tc.wantExposes {
				t.Fatalf("expected %d exposes, got %d", tc.wantExposes, len(result.Exposes))
			}

			if tc.wantExposes == 0 {
				return
			}

			assertExposeDataCount(t, result.Exposes[0], tc.wantData)
		})
	}
}

func createMockDeviceWithExposes(id string, name string, exposeNames []string, exposeType string, timestamp time.Time, data any) *devices.Device {
	device1 := &devices.Device{}
	device1.Id = id
	device1.FriendlyName = name
	device1.ConnectionType = "mqtt"
	device1.Description = fmt.Sprintf("Test device %s description", id)
	device1.PowerSource = "mains"
	device1.LastSeen = timestamp.Format(time.RFC3339)
	device1.Exposes = make(map[string]*devices.Entity)

	for i := 0; i < len(exposeNames); i++ {

		property := exposeNames[i]

		ent1 := devices.NewEntity(property)
		ent1.Description = fmt.Sprintf("%s readings", property)
		ent1.Name = property
		ent1.Unit = "test"
		ent1.Data.SetValue(data)
		ent1.Type = exposeType

		device1.Exposes[property] = ent1
		device1.Exposes[property].Attributes = make(map[string]any)
		device1.Exposes[property].Attributes["min"] = 0.0
		device1.Exposes[property].Attributes["max"] = 255.0
	}

	return device1
}

func createMockDevice(id string, name string, numOfExposes int, exposeType string, timestamp time.Time, data any) *devices.Device {
	device1 := &devices.Device{}
	device1.Id = id
	device1.FriendlyName = name
	device1.ConnectionType = "mqtt"
	device1.Description = fmt.Sprintf("Test device %s description", id)
	device1.PowerSource = "mains"
	device1.LastSeen = timestamp.Format(time.RFC3339)
	device1.Exposes = make(map[string]*devices.Entity)

	for i := 0; i < numOfExposes; i++ {

		property := fmt.Sprintf("property_%v_%v", id, (i + 1))

		ent1 := devices.NewEntity(property)
		ent1.Description = fmt.Sprintf("%s readings", property)
		ent1.Name = property
		ent1.Unit = "test"
		ent1.Data.SetValue(data)
		ent1.Type = exposeType

		device1.Exposes[property] = ent1
		device1.Exposes[property].Attributes = make(map[string]any)
		device1.Exposes[property].Attributes["min"] = 0.0
		device1.Exposes[property].Attributes["max"] = 255.0
	}

	return device1
}

func TestExposeBinaryEventsResultCollect(t *testing.T) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	result := domain.NewExposeBinaryEventsResult("state", from, to)

	testCases := []struct {
		timestamp time.Time
		value     string
	}{
		{timestamp: from.Add(time.Hour), value: "on"},
		{timestamp: from.Add(time.Hour * 2), value: "off"},
		{timestamp: from.Add(time.Hour * 3), value: "on"},
		{timestamp: from.Add(time.Hour * 4), value: "off"},
	}

	for _, tc := range testCases {
		boolVal, _ := utils.ConvertToBool(tc.value)
		valueBytes, err := utils.AnyToByteArray(boolVal)
		if err != nil {
			t.Fatalf("failed to marshal value: %v", err)
		}

		err = result.Collect(tc.timestamp, valueBytes)
		if err != nil {
			t.Fatalf("failed to collect data: %v", err)
		}
	}

	if len(result.Data) != len(testCases) {
		t.Errorf("expected %d data points, got %d", len(testCases), len(result.Data))
	}

	for i, tc := range testCases {
		if result.Data[i].Timestamp != tc.timestamp.UnixMilli() {
			t.Errorf("data[%d] timestamp mismatch: want %v, got %v",
				i, tc.timestamp.UnixMilli(), result.Data[i].Timestamp)
		}
		val, _ := utils.ConvertToBool(tc.value)
		if result.Data[i].Value != val {
			t.Errorf("data[%d] value mismatch: want %s, got %v",
				i, tc.value, result.Data[i].Value)
		}
	}
}

func TestExposeBinaryEventsResultJSON(t *testing.T) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	original := domain.NewExposeBinaryEventsResult("state", from, to)

	// Add some test data
	testData := []struct {
		timestamp time.Time
		value     string
	}{
		{timestamp: from.Add(time.Hour), value: "on"},
		{timestamp: from.Add(time.Hour * 2), value: "off"},
		{timestamp: from.Add(time.Hour * 3), value: "on"},
	}

	for _, td := range testData {
		boolVal, _ := utils.ConvertToBool(td.value)
		valueBytes, _ := utils.AnyToByteArray(boolVal)
		original.Collect(td.timestamp, valueBytes)
	}

	// Test marshaling
	_, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	// Test as part of DeviceMetricsResult
	deviceResult := domain.NewDeviceMetricsResult("test-device")
	deviceResult.Add(original)

	deviceJSON, err := json.Marshal(deviceResult)
	if err != nil {
		t.Fatalf("failed to marshal device result: %v", err)
	}

	// Test unmarshaling
	var unmarshaled domain.DeviceMetricsResult
	err = json.Unmarshal(deviceJSON, &unmarshaled)
	if err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	if unmarshaled.DeviceId != "test-device" {
		t.Errorf("device ID mismatch: want test-device, got %s", unmarshaled.DeviceId)
	}

	if len(unmarshaled.Exposes) != 1 {
		t.Fatalf("expected 1 expose, got %d", len(unmarshaled.Exposes))
	}

	binaryResult := domain.ToExposeBinaryEventsResult(unmarshaled.Exposes[0])
	if binaryResult == nil {
		t.Fatal("failed to convert to binary events result")
	}

	if binaryResult.Name != "state" {
		t.Errorf("name mismatch: want state, got %s", binaryResult.Name)
	}

	if binaryResult.Type != "binary" {
		t.Errorf("type mismatch: want binary, got %s", binaryResult.Type)
	}

	if binaryResult.From != from.UnixMilli() {
		t.Errorf("from mismatch: want %v, got %v", from.UnixMilli(), binaryResult.From)
	}

	if binaryResult.To != to.UnixMilli() {
		t.Errorf("to mismatch: want %v, got %v", to.UnixMilli(), binaryResult.To)
	}

	if len(binaryResult.Data) != len(testData) {
		t.Errorf("data length mismatch: want %d, got %d", len(testData), len(binaryResult.Data))
	}

	for i, td := range testData {
		if binaryResult.Data[i].Timestamp != td.timestamp.UnixMilli() {
			t.Errorf("data[%d] timestamp mismatch: want %v, got %v",
				i, td.timestamp.UnixMilli(), binaryResult.Data[i].Timestamp)
		}
		val, _ := utils.ConvertToBool(td.value)

		if binaryResult.Data[i].Value != val {
			t.Errorf("data[%d] value mismatch: want %s, got %v",
				i, td.value, binaryResult.Data[i].Value)
		}
	}
}

func TestNewExposeResultBinaryType(t *testing.T) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	result, err := domain.NewExposeResult("state", "binary", domain.AggNone, from, to)
	if err != nil {
		t.Fatalf("failed to create binary expose result: %v", err)
	}

	if result.GetType() != "binary" {
		t.Errorf("type mismatch: want binary, got %s", result.GetType())
	}

	binaryResult := domain.ToExposeBinaryEventsResult(result)
	if binaryResult == nil {
		t.Fatal("failed to convert to binary events result")
	}

	if binaryResult.Name != "state" {
		t.Errorf("name mismatch: want state, got %s", binaryResult.Name)
	}

	if binaryResult.From != from.UnixMilli() {
		t.Errorf("from mismatch: want %v, got %v", from.UnixMilli(), binaryResult.From)
	}

	if binaryResult.To != to.UnixMilli() {
		t.Errorf("to mismatch: want %v, got %v", to.UnixMilli(), binaryResult.To)
	}

	// Test that it properly collects data
	testValue := "on"
	boolVal, _ := utils.ConvertToBool(testValue)
	valueBytes, _ := utils.AnyToByteArray(boolVal)
	testTime := from.Add(time.Hour)

	err = result.Collect(testTime, valueBytes)
	if err != nil {
		t.Fatalf("failed to collect data: %v", err)
	}

	if binaryResult.Size() != 1 {
		t.Errorf("size mismatch: want 1, got %d", binaryResult.Size())
	}
}

func TestExposeBinaryEventsResultFlush(t *testing.T) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	result := domain.NewExposeBinaryEventsResult("state", from, to)

	// Add some test data
	testValue := "on"
	boolVal, _ := utils.ConvertToBool(testValue)
	valueBytes, _ := utils.AnyToByteArray(boolVal)
	testTime := from.Add(time.Hour)

	result.Collect(testTime, valueBytes)

	// Flush should do nothing for binary events (no state to finalize)
	result.Flush()

	// Verify data is still intact
	if len(result.Data) != 1 {
		t.Errorf("expected 1 data point after flush, got %d", len(result.Data))
	}

	if result.Data[0].Value != boolVal {
		t.Errorf("value changed after flush: want %s, got %v", testValue, result.Data[0].Value)
	}
}

func TestTailCacheReturnsRecentData(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	tailWindow := 2 * time.Minute
	repo, mockClock, err := utils_test.CreateMetricsRepoWithTailWindow(tempfile, tailWindow)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()

	// Build device
	dev := createMockDevice("dev1", "testdev", 1, "numeric", now, nil)

	ts1 := now.Add(-30 * time.Second)
	ts2 := now.Add(-10 * time.Second)

	mockClock.SetMockTime(ts1)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(10)})

	mockClock.SetMockTime(ts2)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(20)})

	// Query inside the tail window
	result, err := repo.ViewDeviceTimeRange(dev, now.Add(-1*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}

	events := result.Exposes[0]
	numeric := domain.ToNumericExposeResults(events)

	if len(numeric.Data) != 2 {
		t.Fatalf("expected 2 tail-cache entries, got %d", len(numeric.Data))
	}

	if numeric.Data[0].Y != 10 || numeric.Data[1].Y != 20 {
		t.Fatalf("unexpected values: %+v", numeric.Data)
	}
}

func TestTailCacheMixedWithDatabaseData(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	tailWindow := 1 * time.Minute
	repo, mockClock, err := utils_test.CreateMetricsRepoWithTailWindow(tempfile, tailWindow)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	dev := createMockDevice("dev1", "testdev", 1, "numeric", now, nil)

	// Bolt event (older than tail window)
	tsBolt := now.Add(-2 * time.Minute)
	mockClock.SetMockTime(tsBolt)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(10)})

	// Tail-cache event (recent)
	tsTail := now.Add(-10 * time.Second)
	mockClock.SetMockTime(tsTail)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(20)})

	result, err := repo.ViewDeviceTimeRange(dev, now.Add(-3*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}

	numeric := domain.ToNumericExposeResults(result.Exposes[0])

	if len(numeric.Data) != 2 {
		t.Fatalf("expected 2 mixed events (Bolt + tail), got %d", len(numeric.Data))
	}

	if numeric.Data[0].Y != 10 || numeric.Data[1].Y != 20 {
		t.Fatalf("unexpected merge order: %+v", numeric.Data)
	}
}

func TestTailCachePruning(t *testing.T) {
	tempfile := utils_test.Tempfile()
	defer os.Remove(tempfile)

	tailWindow := 30 * time.Second
	repo, mockClock, err := utils_test.CreateMetricsRepoWithTailWindow(tempfile, tailWindow)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	dev := createMockDevice("dev1", "testdev", 1, "numeric", now, nil)

	// old entry (should be pruned)
	tsOld := now.Add(-1 * time.Minute)
	mockClock.SetMockTime(tsOld)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(10)})

	// new entry (inside window)
	tsNew := now.Add(-5 * time.Second)
	mockClock.SetMockTime(tsNew)
	repo.Store(dev.Id, map[string]any{"property_dev1_1": float32(20)})

	// Query entire range
	result, _ := repo.ViewDeviceTimeRange(dev, now.Add(-2*time.Minute), now)

	numeric := domain.ToNumericExposeResults(result.Exposes[0])

	if len(numeric.Data) != 2 {
		t.Fatalf("expected 2 results: one Bolt (old), one tail-cache (new); got %d", len(numeric.Data))
	}

	if numeric.Data[1].Y != 20 {
		t.Fatalf("new tail-cache event missing or incorrect: %+v", numeric.Data)
	}
}

func storeExposeValues(t *testing.T, repo *metricsstorage.MetricsRepo, mockClock *mocks.MockClock, deviceID string, exposeName string, timestamps []time.Time, values []any) {
	t.Helper()

	for i, timestamp := range timestamps {
		mockClock.SetMockTime(timestamp)
		if err := repo.Store(deviceID, map[string]any{exposeName: values[i]}); err != nil {
			t.Fatalf("failed to store metrics: %v", err)
		}
	}
}

func makeCollectors(t *testing.T, exposeName string, exposeType string, from time.Time, to time.Time) map[string]domain.ExposeResult {
	t.Helper()

	collector, err := domain.NewExposeResult(exposeName, exposeType, domain.AggNone, from, to)
	if err != nil {
		t.Fatalf("failed to create collector: %v", err)
	}

	return map[string]domain.ExposeResult{
		exposeName: collector,
	}
}

func assertExposeDataCount(t *testing.T, expose domain.ExposeResult, want int) {
	t.Helper()

	if numeric := domain.ToNumericExposeResults(expose); numeric != nil {
		if len(numeric.Data) != want {
			t.Fatalf("expected %d numeric points, got %d", want, len(numeric.Data))
		}
		return
	}

	if binary := domain.ToExposeBinaryEventsResult(expose); binary != nil {
		if len(binary.Data) != want {
			t.Fatalf("expected %d binary points, got %d", want, len(binary.Data))
		}
		return
	}

	if enum := domain.ToTimeRangeExposeResults(expose); enum != nil {
		if len(enum.Data) != want {
			t.Fatalf("expected %d enum points, got %d", want, len(enum.Data))
		}
		return
	}

	t.Fatalf("unknown expose result type")
}

func TestHistoryTailBoundsAndScanCancellation(t *testing.T) {
	filename := utils_test.Tempfile()
	repo, clock, err := utils_test.CreateMetricsRepoWithTailWindow(filename, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { repo.Close(); os.Remove(filename) }()
	base := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	for _, seconds := range []int{20, 40, 60, 80} {
		clock.SetMockTime(base.Add(time.Duration(seconds) * time.Second))
		if err := repo.Store("history-device", map[string]any{"temperature": float32(seconds)}); err != nil {
			t.Fatal(err)
		}
	}
	clock.SetMockTime(base.Add(100 * time.Second))
	read := func(from, to time.Time, budget *domain.HistoryBudget) (*domain.HistoryResult, error) {
		result := &domain.HistoryResult{Name: "temperature", Type: "numeric", From: from.UnixMilli(), To: to.UnixMilli(), Limit: 10001, Budget: budget}
		_, err := repo.QueryDevice("history-device", from, to, nil, map[string]domain.ExposeResult{"temperature": result})
		return result, err
	}
	budget := func() *domain.HistoryBudget {
		return &domain.HistoryBudget{Context: context.Background(), Remaining: 100}
	}
	all, err := read(base, base.Add(100*time.Second), budget())
	if err != nil || len(all.Data) != 4 {
		t.Fatalf("split boundary duplicated/lost: %+v, %v", all.Data, err)
	}
	boundary, err := read(base, base.Add(40*time.Second), budget())
	if err != nil || len(boundary.Data) != 2 {
		t.Fatalf("inclusive end at split boundary duplicated/lost: %+v, %v", boundary.Data, err)
	}
	narrow, err := read(base.Add(65*time.Second), base.Add(85*time.Second), budget())
	if err != nil || len(narrow.Data) != 1 || narrow.Data[0].Value != float32(80) {
		t.Fatalf("tail escaped bounds: %+v, %v", narrow.Data, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := read(base, base.Add(100*time.Second), &domain.HistoryBudget{Context: ctx, Remaining: 100}); err != context.Canceled {
		t.Fatalf("scan ignored cancellation: %v", err)
	}
	if _, err := read(base, base.Add(100*time.Second), &domain.HistoryBudget{Context: context.Background(), Remaining: 1}); err == nil {
		t.Fatal("scan budget ignored")
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, clock, err = utils_test.CreateMetricsRepoWithTailWindow(filename, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	clock.SetMockTime(base.Add(100 * time.Second))
	restored, err := read(base, base.Add(100*time.Second), budget())
	if err != nil || len(restored.Data) != 4 {
		t.Fatalf("empty cache hid recent persisted history: %+v, %v", restored.Data, err)
	}
}

func TestDeleteBeforeKeepsCutoffAndNewerReadings(t *testing.T) {
	filename := utils_test.Tempfile()
	t.Cleanup(func() { _ = os.Remove(filename) })
	clock := mocks.NewMockClock(nil)
	repo, err := utils_test.CreateMetricsRepoWithClock(filename, clock)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cutoff := base.Add(time.Hour)
	for _, at := range []time.Time{base, base.Add(30 * time.Minute), cutoff, cutoff.Add(30 * time.Minute)} {
		clock.SetMockTime(at)
		if err := repo.Store("device", map[string]any{"temperature": 1.0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.DeleteBefore(cutoff); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	var keys [][]byte
	if err := kvdb.ViewNestedRanges("device", []string{"temperature"}, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, func(_ string, key, _ []byte) error {
		keys = append(keys, append([]byte(nil), key...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("retained %d readings, want the cutoff and newer reading", len(keys))
	}
	for _, key := range keys {
		if len(key) != 8 {
			t.Fatalf("v2 key length = %d, want 8", len(key))
		}
		nanos := int64(binary.BigEndian.Uint64(key) ^ (1 << 63))
		at := time.Unix(0, nanos).UTC()
		if at.Before(cutoff) {
			t.Fatalf("retained reading %s older than cutoff %s", at, cutoff)
		}
	}
}

func TestPruneRemovesOnlyExpiredReadings(t *testing.T) {
	filename := utils_test.Tempfile()
	t.Cleanup(func() { _ = os.Remove(filename) })
	clock := mocks.NewMockClock(nil)
	repo, err := utils_test.CreateMetricsRepoWithClock(filename, clock)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{now.Add(-48 * time.Hour), now.Add(-25 * time.Hour), now.Add(-1 * time.Hour)} {
		clock.SetMockTime(at)
		if err := repo.Store("device", map[string]any{"temperature": 1.0}); err != nil {
			t.Fatal(err)
		}
	}
	clock.SetMockTime(now)
	if err := repo.Prune(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	count := 0
	if err := kvdb.ViewNestedRanges("device", []string{"temperature"}, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, func(_ string, _, _ []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("prune retained %d readings, want 1", count)
	}
}

func TestMaintenanceRecordsPruneOutcome(t *testing.T) {
	filename := utils_test.Tempfile()
	t.Cleanup(func() { _ = os.Remove(filename) })
	repo, clock, err := utils_test.CreateMetricsRepo(filename)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(now.Add(-48 * time.Hour))
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	clock.SetMockTime(now)

	if err := repo.Prune(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	status := repo.Maintenance()
	if status.LastStartedAt.IsZero() || status.LastFinishedAt.IsZero() || status.LastError != "" {
		t.Fatalf("successful prune status = %+v", status)
	}
	if status.WriteCount != 1 || status.FlushCount != 1 || status.PrunedReadings != 1 || status.LastWriteAt.IsZero() || status.LastWriteError != "" {
		t.Fatalf("metrics counters = %+v", status)
	}
	if status.MigrationState != domain.MigrationStateComplete {
		t.Fatalf("migration state = %q, want complete", status.MigrationState)
	}

	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repo.Prune(24 * time.Hour); err == nil {
		t.Fatal("prune on a closed database returned nil error")
	}
	status = repo.Maintenance()
	if status.LastError != "prune_failed" || status.LastFinishedAt.IsZero() {
		t.Fatalf("failed prune status = %+v", status)
	}
}

func BenchmarkStore(b *testing.B) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		b.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	dev := createMockDevice("bench-store", "bench", 8, "numeric", time.Now(), nil)
	payload := map[string]any{}
	for name := range dev.Exposes {
		payload[name] = float32(21.5)
	}
	base := time.Now().UTC()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		clock.SetMockTime(base.Add(time.Duration(i) * time.Millisecond))
		if err := repo.Store(dev.Id, payload); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBufferedStore(b *testing.B) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		b.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	dev := createMockDevice("bench-buffered", "bench", 8, "numeric", time.Now(), nil)
	payload := map[string]any{}
	for name := range dev.Exposes {
		payload[name] = float32(21.5)
	}
	base := time.Now().UTC()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		clock.SetMockTime(base.Add(time.Duration(i) * time.Millisecond))
		if err := repo.Store(dev.Id, payload); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if err := repo.(*metricsstorage.MetricsRepo).Flush(context.Background()); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkQueryRange(b *testing.B) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		b.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	dev := createMockDevice("bench-query", "bench", 8, "numeric", time.Now(), nil)
	payload := map[string]any{}
	for name := range dev.Exposes {
		payload[name] = float32(21.5)
	}
	base := time.Now().UTC().Add(-24 * time.Hour)
	const samples = 2_000
	for i := 0; i < samples; i++ {
		clock.SetMockTime(base.Add(time.Duration(i) * time.Second))
		if err := repo.Store(dev.Id, payload); err != nil {
			b.Fatal(err)
		}
	}
	from, to := base, base.Add(time.Duration(samples)*time.Second)
	expose := "property_bench-query_1"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector, err := domain.NewExposeResult(expose, "numeric", domain.AggNone, from, to)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := repo.QueryDevice(dev.Id, from, to, nil, map[string]domain.ExposeResult{expose: collector}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPrune(b *testing.B) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "metrics.db"), "metrics")
		if err != nil {
			b.Fatal(err)
		}
		clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
		repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
		if err != nil {
			b.Fatal(err)
		}
		dev := createMockDevice("bench-prune", "bench", 4, "numeric", time.Now(), nil)
		base := time.Now().UTC().Add(-48 * time.Hour)
		for n := 0; n < 5_000; n++ {
			clock.SetMockTime(base.Add(time.Duration(n) * time.Second))
			if err := repo.Store(dev.Id, map[string]any{"property_bench-prune_1": float32(n)}); err != nil {
				b.Fatal(err)
			}
		}
		clock.SetMockTime(time.Now().UTC())
		b.StartTimer()
		if err := repo.Prune(24 * time.Hour); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		_ = repo.Close()
	}
}

func writeLegacyReading(t *testing.T, kvdb utilsstorage.KeyValueDatabase, clock *mocks.MockClock, deviceID, expose string, at time.Time, value any) {
	t.Helper()
	clock.SetMockTime(at)
	key := domain.NewTimestampedKeyGenerator(clock).CreateKeyFromTimestamp(expose, at)
	encoded, err := utils.AnyToByteArray(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := kvdb.SetBatch(deviceID, map[string]any{string(key): encoded}, func(k string, v any) ([]byte, []byte, error) {
		return []byte(k), v.([]byte), nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsMigrationReadsLegacyDataAndActivatesV2(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeLegacyReading(t, kvdb, clock, "legacy-device", "temperature", base, float32(10))
	writeLegacyReading(t, kvdb, clock, "legacy-device", "temperature", base.Add(time.Minute), float32(20))

	clock.SetMockTime(base.Add(2 * time.Minute))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	dev := createMockDevice("legacy-device", "legacy", 1, "numeric", base, nil)
	dev.Exposes["temperature"] = devices.NewEntity("temperature")
	dev.Exposes["temperature"].Type = "numeric"
	collector, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.QueryDevice(dev.Id, base, base.Add(2*time.Minute), nil, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil {
		t.Fatal(err)
	}
	numeric := domain.ToNumericExposeResults(result.Exposes[0])
	if numeric == nil || len(numeric.Data) != 2 || numeric.Data[0].Y != 10 || numeric.Data[1].Y != 20 {
		t.Fatalf("migrated data = %+v", result.Exposes)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	// v1 keys are retained for rollback and old-data reads.
	legacy, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = legacy.Close() }()
	legacyCount := 0
	if err := legacy.ViewInRange("legacy-device", []byte(""), []byte{0xff}, func(_, value []byte) error {
		if value != nil {
			legacyCount++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if legacyCount != 2 {
		t.Fatalf("retained v1 readings = %d, want 2", legacyCount)
	}
}

func TestMetricsMigrationIsIdempotentWithPartialV2Data(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeLegacyReading(t, kvdb, clock, "legacy-device", "temperature", base, float32(10))
	// A previous crash left one v2 row but no completion marker.
	if err := kvdb.WriteBatch([]utilsstorage.BatchEntry{{
		Bucket: "legacy-device", SubBucket: "temperature",
		Key: encodeTimestampForTest(base), Value: mustEncodeMetricValue(t, float32(10)),
	}}); err != nil {
		t.Fatal(err)
	}

	clock.SetMockTime(base.Add(time.Minute))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	dev := createMockDevice("legacy-device", "legacy", 1, "numeric", base, nil)
	dev.Exposes["temperature"] = devices.NewEntity("temperature")
	dev.Exposes["temperature"].Type = "numeric"
	collector, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.QueryDevice(dev.Id, base, base.Add(time.Minute), nil, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil {
		t.Fatal(err)
	}
	numeric := domain.ToNumericExposeResults(result.Exposes[0])
	if numeric == nil || len(numeric.Data) != 1 {
		t.Fatalf("idempotent migration data = %+v", result.Exposes)
	}
}

type failWriteBatchAfter struct {
	utilsstorage.KeyValueDatabase
	remaining int
}

func (f *failWriteBatchAfter) WriteBatch(entries []utilsstorage.BatchEntry) error {
	if f.remaining <= 0 {
		return errors.New("injected batch failure")
	}
	if err := f.KeyValueDatabase.WriteBatch(entries); err != nil {
		return err
	}
	f.remaining--
	return nil
}

// failCursorAfterFirstBatch fails the cursor save immediately after a successful
// WriteBatch, simulating a crash after the first nested v2 batch is committed.
type failCursorAfterFirstBatch struct {
	utilsstorage.KeyValueDatabase
	failSet bool
}

func (f *failCursorAfterFirstBatch) WriteBatch(entries []utilsstorage.BatchEntry) error {
	if err := f.KeyValueDatabase.WriteBatch(entries); err != nil {
		return err
	}
	f.failSet = true
	return nil
}

func (f *failCursorAfterFirstBatch) Set(key, value []byte) error {
	if f.failSet && string(key) == "metrics_migration_cursor" {
		return errors.New("injected cursor save failure")
	}
	return f.KeyValueDatabase.Set(key, value)
}

// probeMigrationDatabase fails when migration rescans a bucket or key prefix that the
// persisted cursor already covered.
type probeMigrationDatabase struct {
	utilsstorage.KeyValueDatabase
	skipBucket  string
	noEmptyFrom string
	t           *testing.T
}

func (p *probeMigrationDatabase) ViewInRange(bucket string, from, to []byte, callback func(key, value []byte) error) error {
	if bucket == p.skipBucket {
		p.t.Fatalf("migration rescanned completed device %q", bucket)
	}
	if bucket == p.noEmptyFrom && len(from) == 0 {
		p.t.Fatalf("migration restarted device %q from the first key", bucket)
	}
	return p.KeyValueDatabase.ViewInRange(bucket, from, to, callback)
}

func writeLegacyBatch(t *testing.T, kvdb utilsstorage.KeyValueDatabase, deviceID, expose string, base time.Time, count int) {
	t.Helper()
	clock := mocks.NewMockClock(nil)
	generator := domain.NewTimestampedKeyGenerator(clock)
	encoded, err := utils.AnyToByteArray(float32(10))
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]utilsstorage.BatchEntry, 0, count)
	for i := 0; i < count; i++ {
		at := base.Add(time.Duration(i) * time.Millisecond)
		entries = append(entries, utilsstorage.BatchEntry{
			Bucket: deviceID,
			Key:    generator.CreateKeyFromTimestamp(expose, at),
			Value:  encoded,
		})
	}
	if err := kvdb.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsMigrationResumesFromPersistedCursor(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base.Add(time.Hour))
	writeLegacyBatch(t, kvdb, "a-device", "temperature", base, 1)
	// More than one migration batch so the first run stops mid-device after batch two.
	writeLegacyBatch(t, kvdb, "b-device", "temperature", base, 1001)

	failing := &failWriteBatchAfter{KeyValueDatabase: kvdb, remaining: 2}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(failing, clock, 0); err == nil {
		t.Fatal("injected batch failure was not returned")
	}

	// The cursor must point at b-device after its first batch; a-device is complete.
	inspect, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	rawCursor, err := inspect.Get([]byte("metrics_migration_cursor"))
	if err != nil || len(rawCursor) == 0 {
		t.Fatalf("migration cursor = %q, err=%v", rawCursor, err)
	}
	var cursor struct {
		Device     string `json:"device"`
		AfterKey   []byte `json:"afterKey"`
		DeviceDone bool   `json:"deviceDone"`
	}
	if err := json.Unmarshal(rawCursor, &cursor); err != nil {
		t.Fatal(err)
	}
	if cursor.Device != "b-device" || len(cursor.AfterKey) == 0 || cursor.DeviceDone {
		t.Fatalf("cursor after interruption = %+v", cursor)
	}
	layout, err := inspect.Get([]byte("metrics_layout"))
	if err != nil || len(layout) != 0 {
		t.Fatalf("layout marker before completion = %q, err=%v", layout, err)
	}
	if err := inspect.Close(); err != nil {
		t.Fatal(err)
	}

	resumedDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	// A legacy device bucket created after the interrupted pass sorts before the
	// cursor; resume must still migrate it rather than skipping it as complete.
	writeLegacyBatch(t, resumedDB, "0-device", "temperature", base, 2)
	probe := &probeMigrationDatabase{
		KeyValueDatabase: resumedDB,
		skipBucket:       "a-device",
		noEmptyFrom:      "b-device",
		t:                t,
	}
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(probe, clock, 0)
	if err != nil {
		t.Fatalf("resumed migration: %v", err)
	}
	if status := repo.Maintenance(); status.MigrationState != "complete" {
		t.Fatalf("migration state = %q, want complete", status.MigrationState)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	verify, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verify.Close() }()
	if layout, err := verify.Get([]byte("metrics_layout")); err != nil || string(layout) != "2" {
		t.Fatalf("layout marker = %q, err=%v", layout, err)
	}
	if cursor, err := verify.Get([]byte("metrics_migration_cursor")); err != nil || len(cursor) != 0 {
		t.Fatalf("cursor after completion = %q, err=%v", cursor, err)
	}
	for device, want := range map[string]int{"0-device": 2, "a-device": 1, "b-device": 1001} {
		got := 0
		from := encodeTimestampForTest(base.Add(-time.Second))
		to := encodeTimestampForTest(base.Add(time.Hour))
		if err := verify.ViewNestedRanges(device, []string{"temperature"}, from, to, func(_ string, _, _ []byte) error {
			got++
			return nil
		}); err != nil {
			t.Fatalf("read migrated %s: %v", device, err)
		}
		if got != want {
			t.Fatalf("migrated %s readings = %d, want %d", device, got, want)
		}
	}
}

func TestMetricsMigrationIgnoresMalformedCursor(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	writeLegacyReading(t, kvdb, clock, "legacy-device", "temperature", base, float32(10))
	if err := kvdb.Set([]byte("metrics_migration_cursor"), []byte("{not-json")); err != nil {
		t.Fatal(err)
	}
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		t.Fatalf("migration with malformed cursor: %v", err)
	}
	defer func() { _ = repo.Close() }()
	if status := repo.Maintenance(); status.MigrationState != "complete" {
		t.Fatalf("migration state = %q, want complete", status.MigrationState)
	}
}

func encodeTimestampForTest(t time.Time) []byte {
	var buffer [8]byte
	binary.BigEndian.PutUint64(buffer[:], uint64(t.UnixNano())^(1<<63))
	return buffer[:]
}

func mustEncodeMetricValue(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := domain.EncodeMetricValue(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestBufferedMetricsReadYourWritesThroughTailCache(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, time.Minute, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	dev := createMockDevice("device", "device", 1, "numeric", base, nil)
	dev.Exposes["temperature"] = devices.NewEntity("temperature")
	dev.Exposes["temperature"].Type = "numeric"
	collector, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil {
		t.Fatal(err)
	}
	numeric := domain.ToNumericExposeResults(result.Exposes[0])
	if numeric == nil || len(numeric.Data) != 1 {
		t.Fatalf("read-your-writes result = %+v", result.Exposes)
	}
}

func TestBufferedMetricsFlushOnClosePersistsSamples(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	repo2, err := metricsstorage.NewMetricsRepoFromDatabase(reopened, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo2.Close() }()
	dev := createMockDevice("device", "device", 1, "numeric", base, nil)
	dev.Exposes["temperature"] = devices.NewEntity("temperature")
	dev.Exposes["temperature"].Type = "numeric"
	collector, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo2.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil {
		t.Fatal(err)
	}
	numeric := domain.ToNumericExposeResults(result.Exposes[0])
	if numeric == nil || len(numeric.Data) != 1 {
		t.Fatalf("persisted buffer result = %+v", result.Exposes)
	}
}

func TestPurgeDropsPendingBufferedSamples(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteBefore(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.(*metricsstorage.MetricsRepo).Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	dev := createMockDevice("device", "device", 1, "numeric", base, nil)
	dev.Exposes["temperature"] = devices.NewEntity("temperature")
	dev.Exposes["temperature"].Type = "numeric"
	collector, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil && !errors.Is(err, berrors.ErrBucketNotFound) {
		t.Fatal(err)
	}
	if err == nil && len(result.Exposes) != 0 {
		t.Fatalf("purge left pending readings: %+v", result.Exposes)
	}
}

func TestBufferedMetricsCoalescesWrites(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 100; i++ {
		clock.SetMockTime(base.Add(time.Duration(i) * time.Millisecond))
		if err := repo.Store("device", map[string]any{"temperature": float32(i)}); err != nil {
			t.Fatal(err)
		}
	}
	status := repo.Maintenance()
	if status.WriteCount != 0 || status.FlushCount != 0 {
		t.Fatalf("samples flushed before the interval: %+v", status)
	}
	if err := repo.(*metricsstorage.MetricsRepo).Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	status = repo.Maintenance()
	if status.WriteCount != 100 || status.FlushCount != 1 {
		t.Fatalf("coalesced counters = %+v, want 100 writes in 1 flush", status)
	}
}

func TestMetricsRepoCompactPreservesTheDatabaseAndReclaimsPages(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 500; i++ {
		clock.SetMockTime(base.Add(time.Duration(i) * time.Second))
		if err := repo.Store("device", map[string]any{"temperature": float32(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.DeleteBefore(base.Add(250 * time.Second)); err != nil {
		t.Fatal(err)
	}
	result, err := repo.Compact()
	if err != nil {
		t.Fatal(err)
	}
	if result.After >= result.Before {
		t.Fatalf("compaction did not reclaim pages: %d -> %d", result.Before, result.After)
	}
	clock.SetMockTime(base.Add(501 * time.Second))
	if err := repo.Store("device", map[string]any{"temperature": float32(99)}); err != nil {
		t.Fatalf("store after compaction: %v", err)
	}
	if status := repo.Maintenance(); status.WriteCount == 0 {
		t.Fatal("maintenance counters stopped after compaction")
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	from := encodeTimestampForTest(base.Add(250 * time.Second))
	to := encodeTimestampForTest(base.Add(502 * time.Second))
	count := 0
	if err := reopened.ViewNestedRanges("device", []string{"temperature"}, from, to, func(_ string, _, _ []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 251 {
		t.Fatalf("retained readings after compaction = %d, want 251", count)
	}
}

func TestPruneDeletesBothLayoutsAndCountsAuthoritativeReadings(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeLegacyReading(t, kvdb, clock, "device", "temperature", base, float32(10))

	clock.SetMockTime(base.Add(2 * time.Hour))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Store("device", map[string]any{"temperature": float32(20)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Prune(time.Hour); err != nil {
		t.Fatal(err)
	}
	status := repo.Maintenance()
	if status.PrunedReadings != 1 {
		t.Fatalf("pruned readings = %d, want one logical reading", status.PrunedReadings)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	v1Count := 0
	if err := reopened.ViewInRange("device", []byte(""), []byte{0xff}, func(_ []byte, value []byte) error {
		if value != nil {
			v1Count++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if v1Count != 0 {
		t.Fatalf("v1 readings after prune = %d, want 0", v1Count)
	}
	v2Count := 0
	if err := reopened.ViewNestedRanges("device", []string{"temperature"}, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, func(_ string, _, _ []byte) error {
		v2Count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if v2Count != 1 {
		t.Fatalf("v2 readings after prune = %d, want 1", v2Count)
	}
}

type failingBatchDatabase struct {
	utilsstorage.KeyValueDatabase
}

func (f failingBatchDatabase) WriteBatch([]utilsstorage.BatchEntry) error {
	return errors.New("injected batch failure")
}

func TestAsyncMigrationFailureIsReportedAndKeepsV1Authoritative(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeLegacyReading(t, kvdb, clock, "device", "temperature", base, float32(10))

	clock.SetMockTime(base.Add(2 * time.Hour))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(failingBatchDatabase{KeyValueDatabase: kvdb}, clock, 0, metricsstorage.WithAsyncMigration())
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := repo.(*metricsstorage.MetricsRepo).WaitForMigration(waitCtx); err == nil {
		t.Fatal("injected migration failure was not returned")
	}
	status := repo.Maintenance()
	if status.MigrationState != "failed" || status.MigrationError != "migration_failed" {
		t.Fatalf("migration status = %q/%q, want failed/migration_failed", status.MigrationState, status.MigrationError)
	}
	if err := repo.Prune(time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := repo.Maintenance().PrunedReadings; got != 1 {
		t.Fatalf("pruned readings before migration = %d, want one v1 reading", got)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBufferedMetricsSnapshotFlushesPendingSamples(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	if status := repo.Maintenance(); status.FlushCount != 0 {
		t.Fatalf("sample flushed before snapshot: %+v", status)
	}

	snapshot, err := repo.(*metricsstorage.MetricsRepo).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	snapshotPath := filepath.Join(t.TempDir(), "snapshot.db")
	file, err := os.Create(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.WriteTo(file); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if status := repo.Maintenance(); status.FlushCount != 1 {
		t.Fatalf("snapshot did not flush pending samples: %+v", status)
	}

	restored, err := utilsstorage.NewBoltKeyValueDatabase(snapshotPath, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	count := 0
	if err := restored.ViewNestedRanges("device", []string{"temperature"}, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, func(_ string, _, _ []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("snapshot readings = %d, want 1", count)
	}
}

func TestQueryDeviceMissingExposeUsesSingleSnapshotAndEmptyResult(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}

	temperature, err := domain.NewExposeResult("temperature", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	humidity, err := domain.NewExposeResult("humidity", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{
		"temperature": temperature,
		"humidity":    humidity,
	})
	if err != nil {
		t.Fatalf("mixed known/missing expose query errored: %v", err)
	}
	if len(result.Exposes) != 1 || result.Exposes[0].Size() != 1 {
		t.Fatalf("mixed expose result = %+v", result.Exposes)
	}

	onlyMissing, err := domain.NewExposeResult("humidity", "numeric", domain.AggNone, base, base)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := repo.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{"humidity": onlyMissing})
	if err != nil {
		t.Fatalf("missing expose query errored instead of returning empty: %v", err)
	}
	if len(empty.Exposes) != 0 {
		t.Fatalf("missing expose result = %+v", empty.Exposes)
	}

	existingWithoutCollectors, err := repo.QueryDevice("device", base, base, nil, map[string]domain.ExposeResult{})
	if err != nil || len(existingWithoutCollectors.Exposes) != 0 {
		t.Fatalf("empty collector query for existing device = %+v, %v", existingWithoutCollectors, err)
	}
	if _, err := repo.QueryDevice("unknown", base, base, nil, map[string]domain.ExposeResult{}); !errors.Is(err, berrors.ErrBucketNotFound) {
		t.Fatalf("empty collector query for missing device error = %v, want ErrBucketNotFound", err)
	}
	if _, err := repo.QueryDevice("unknown", base, base, nil, map[string]domain.ExposeResult{"humidity": onlyMissing}); !errors.Is(err, berrors.ErrBucketNotFound) {
		t.Fatalf("missing device error = %v, want ErrBucketNotFound", err)
	}
}

type blockingBatchDatabase struct {
	utilsstorage.KeyValueDatabase
	entered    chan struct{}
	release    chan struct{}
	finished   chan struct{}
	enterOnce  sync.Once
	finishOnce sync.Once
}

func newBlockingBatchDatabase(db utilsstorage.KeyValueDatabase) *blockingBatchDatabase {
	return &blockingBatchDatabase{
		KeyValueDatabase: db,
		entered:          make(chan struct{}),
		release:          make(chan struct{}),
		finished:         make(chan struct{}),
	}
}

func (b *blockingBatchDatabase) WriteBatch(entries []utilsstorage.BatchEntry) error {
	b.enterOnce.Do(func() { close(b.entered) })
	<-b.release
	err := b.KeyValueDatabase.WriteBatch(entries)
	b.finishOnce.Do(func() { close(b.finished) })
	return err
}

func TestCloseContextReturnsWhenFlusherBlocked(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	blocking := newBlockingBatchDatabase(kvdb)
	clock := mocks.NewMockClock(nil)
	clock.SetMockTime(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(blocking, clock, 0, metricsstorage.WithFlushInterval(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocking.release) }) }
	defer func() {
		release()
		_ = repo.Close()
	}()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocking.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("flusher did not reach the blocked write")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- repo.(*metricsstorage.MetricsRepo).CloseContext(ctx)
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected shutdown deadline error")
		}
	case <-time.After(2 * time.Second):
		release()
		<-done
		t.Fatal("CloseContext waited for the blocked flusher past its deadline")
	}
	release()
	select {
	case <-blocking.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked flusher did not finish after release")
	}
}

func TestCloseContextReturnsWhenWriteLockHeld(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	blocking := newBlockingBatchDatabase(kvdb)
	clock := mocks.NewMockClock(nil)
	clock.SetMockTime(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(blocking, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocking.release) }) }
	defer func() {
		release()
		_ = repo.Close()
	}()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}
	flushDone := make(chan struct{}, 1)
	go func() {
		_ = repo.(*metricsstorage.MetricsRepo).Flush(context.Background())
		flushDone <- struct{}{}
	}()
	select {
	case <-blocking.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("flush did not reach the blocked write")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- repo.(*metricsstorage.MetricsRepo).CloseContext(ctx)
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected shutdown deadline error")
		}
	case <-time.After(2 * time.Second):
		release()
		<-done
		t.Fatal("CloseContext waited for the held write lock past its deadline")
	}
	release()
	select {
	case <-flushDone:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked flush did not finish after release")
	}
}

func TestSnapshotContextReturnsWhenWriteBlocked(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	blocking := newBlockingBatchDatabase(kvdb)
	clock := mocks.NewMockClock(nil)
	clock.SetMockTime(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(blocking, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocking.release) }) }
	defer func() {
		release()
		_ = repo.Close()
	}()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := repo.(*metricsstorage.MetricsRepo).SnapshotContext(ctx)
		result <- err
	}()
	select {
	case <-blocking.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("snapshot flush did not reach the blocked write")
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected snapshot deadline error")
		}
	case <-time.After(2 * time.Second):
		release()
		<-done
		t.Fatal("SnapshotContext waited for the blocked write past its deadline")
	}
	release()
	select {
	case <-blocking.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked snapshot flush did not finish after release")
	}
}

func TestSnapshotContextRejectsCanceledBeforeFlush(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mocks.NewMockClock(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := repo.(*metricsstorage.MetricsRepo).SnapshotContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("snapshot error = %v, want context.Canceled", err)
	}
}

func TestCloseContextReturnsWhenFinalFlushBlocked(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	blocking := newBlockingBatchDatabase(kvdb)
	clock := mocks.NewMockClock(nil)
	clock.SetMockTime(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(blocking, clock, 0, metricsstorage.WithFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocking.release) }) }
	defer func() {
		release()
		_ = repo.Close()
	}()
	if err := repo.Store("device", map[string]any{"temperature": float32(21.5)}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- repo.(*metricsstorage.MetricsRepo).CloseContext(ctx)
	}()
	select {
	case <-blocking.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("close flush did not reach the blocked write")
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected shutdown deadline error")
		}
	case <-time.After(2 * time.Second):
		release()
		<-done
		t.Fatal("CloseContext waited for the blocked final flush past its deadline")
	}
	release()
	select {
	case <-blocking.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked close flush did not finish after release")
	}
}

func TestMetricsMigrationRevisitDoesNotClobberCursor(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base.Add(time.Hour))
	writeLegacyBatch(t, kvdb, "a-device", "temperature", base, 1)
	writeLegacyBatch(t, kvdb, "b-device", "temperature", base, 1001)
	failing := &failWriteBatchAfter{KeyValueDatabase: kvdb, remaining: 2}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(failing, clock, 0); err == nil {
		t.Fatal("injected batch failure was not returned")
	}
	inspect, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	original, err := inspect.Get([]byte("metrics_migration_cursor"))
	if err != nil || len(original) == 0 {
		t.Fatalf("cursor = %q, err=%v", original, err)
	}
	if err := inspect.Close(); err != nil {
		t.Fatal(err)
	}

	resumedDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	writeLegacyBatch(t, resumedDB, "0-device", "temperature", base, 2)
	// Let the revisited 0-device bucket write once, then fail on the resumed
	// b-device batch so the durable forward cursor must remain untouched.
	revisitThenFail := &failWriteBatchAfter{KeyValueDatabase: resumedDB, remaining: 1}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(revisitThenFail, clock, 0); err == nil {
		t.Fatal("injected post-revisit failure was not returned")
	}
	verify, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verify.Close() }()
	got, err := verify.Get([]byte("metrics_migration_cursor"))
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("cursor after revisit failure = %q, want original %q (err=%v)", got, original, err)
	}
}

func TestMetricsMigrationResumesPartialRevisitWithoutLoss(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base.Add(time.Hour))
	writeLegacyBatch(t, kvdb, "a-device", "temperature", base, 1)
	writeLegacyBatch(t, kvdb, "b-device", "temperature", base, 1001)
	failing := &failWriteBatchAfter{KeyValueDatabase: kvdb, remaining: 2}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(failing, clock, 0); err == nil {
		t.Fatal("initial injected batch failure was not returned")
	}
	inspect, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	original, err := inspect.Get([]byte("metrics_migration_cursor"))
	if err != nil || len(original) == 0 {
		t.Fatalf("forward cursor = %q err=%v", original, err)
	}
	if err := inspect.Close(); err != nil {
		t.Fatal(err)
	}

	resumedDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	// The revisit bucket itself spans multiple batches; let its first batch
	// create the nested v2 bucket and fail its second batch.
	writeLegacyBatch(t, resumedDB, "0-device", "temperature", base, 1001)
	firstRevisitBatch := &failWriteBatchAfter{KeyValueDatabase: resumedDB, remaining: 1}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(firstRevisitBatch, clock, 0); err == nil {
		t.Fatal("revisit batch failure was not returned")
	}
	partial, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := partial.Get([]byte("metrics_migration_cursor"))
	if err != nil || len(raw) == 0 {
		t.Fatalf("cursor after partial revisit = %q err=%v", raw, err)
	}
	var persisted struct {
		Device            string `json:"device"`
		AfterKey          []byte `json:"afterKey"`
		DeviceDone        bool   `json:"deviceDone"`
		RevisitDevice     string `json:"revisitDevice"`
		RevisitAfterKey   []byte `json:"revisitAfterKey"`
		RevisitDeviceDone bool   `json:"revisitDeviceDone"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Device != "b-device" || persisted.DeviceDone || persisted.RevisitDevice != "0-device" ||
		persisted.RevisitDeviceDone || len(persisted.RevisitAfterKey) == 0 {
		t.Fatalf("cursor after partial revisit = %+v", persisted)
	}
	if err := partial.Close(); err != nil {
		t.Fatal(err)
	}

	finalDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(finalDB, clock, 0)
	if err != nil {
		t.Fatalf("final migration: %v", err)
	}
	if status := repo.Maintenance(); status.MigrationState != "complete" {
		t.Fatalf("migration state = %q, want complete", status.MigrationState)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	verify, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verify.Close() }()
	for device, want := range map[string]int{"0-device": 1001, "a-device": 1, "b-device": 1001} {
		got := 0
		from := encodeTimestampForTest(base.Add(-time.Second))
		to := encodeTimestampForTest(base.Add(time.Hour))
		if err := verify.ViewNestedRanges(device, []string{"temperature"}, from, to, func(_ string, _, _ []byte) error {
			got++
			return nil
		}); err != nil {
			t.Fatalf("read migrated %s: %v", device, err)
		}
		if got != want {
			t.Fatalf("migrated %s readings = %d, want %d", device, got, want)
		}
	}
}

func TestMetricsMigrationRevisitMarkerSurvivesCrashAndNewEarlierBucket(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(nil)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock.SetMockTime(base.Add(time.Hour))
	writeLegacyBatch(t, kvdb, "a-device", "temperature", base, 1)
	writeLegacyBatch(t, kvdb, "b-device", "temperature", base, 1001)
	failing := &failWriteBatchAfter{KeyValueDatabase: kvdb, remaining: 2}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(failing, clock, 0); err == nil {
		t.Fatal("initial injected batch failure was not returned")
	}

	resumedDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	writeLegacyBatch(t, resumedDB, "b--device", "temperature", base, 1001)
	cursorFail := &failCursorAfterFirstBatch{KeyValueDatabase: resumedDB}
	if _, err := metricsstorage.NewMetricsRepoFromDatabase(cursorFail, clock, 0); err == nil {
		t.Fatal("injected cursor failure was not returned")
	}
	partial, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := partial.Get([]byte("metrics_migration_cursor"))
	if err != nil || len(raw) == 0 {
		t.Fatalf("cursor after crash = %q err=%v", raw, err)
	}
	var cursor struct {
		Device            string `json:"device"`
		DeviceDone        bool   `json:"deviceDone"`
		RevisitDevice     string `json:"revisitDevice"`
		RevisitDeviceDone bool   `json:"revisitDeviceDone"`
	}
	if err := json.Unmarshal(raw, &cursor); err != nil {
		t.Fatal(err)
	}
	if cursor.Device != "b-device" || cursor.DeviceDone || cursor.RevisitDevice != "b--device" || cursor.RevisitDeviceDone {
		t.Fatalf("in-progress revisit marker after crash = %+v", cursor)
	}
	if err := partial.Close(); err != nil {
		t.Fatal(err)
	}

	finalDB, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	// A new legacy bucket sorting before the in-progress revisit appears before
	// restart; it must not overwrite the pending revisit or be skipped itself.
	writeLegacyBatch(t, finalDB, "0-device", "temperature", base, 2)
	repo, err := metricsstorage.NewMetricsRepoFromDatabase(finalDB, clock, 0)
	if err != nil {
		t.Fatalf("final migration: %v", err)
	}
	if status := repo.Maintenance(); status.MigrationState != "complete" {
		t.Fatalf("migration state = %q, want complete", status.MigrationState)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	verify, err := utilsstorage.NewBoltKeyValueDatabase(filename, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verify.Close() }()
	for device, want := range map[string]int{"0-device": 2, "a-device": 1, "b-device": 1001, "b--device": 1001} {
		got := 0
		from := encodeTimestampForTest(base.Add(-time.Second))
		to := encodeTimestampForTest(base.Add(time.Hour))
		if err := verify.ViewNestedRanges(device, []string{"temperature"}, from, to, func(_ string, _, _ []byte) error {
			got++
			return nil
		}); err != nil {
			t.Fatalf("read migrated %s: %v", device, err)
		}
		if got != want {
			t.Fatalf("migrated %s readings = %d, want %d", device, got, want)
		}
	}
}
