package services_test

import (
	"context"
	"errors"
	bolt "go.etcd.io/bbolt"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	"node-herder/internal/metrics/services"
	"node-herder/models/devices"
	"testing"
	"time"
)

func historyRequest() query.MetricsQueryRequest {
	return query.MetricsQueryRequest{History: true, DeviceIds: []string{"dev1"}, Exposes: []string{"temperature"}, Limit: 10001, Time: domain.TimeQuery{From: time.Unix(100, 0), To: time.Unix(200, 0)}}
}

func TestValidateHistory(t *testing.T) {
	if err := services.ValidateHistory(historyRequest()); err != nil {
		t.Fatal(err)
	}
	cases := []func(*query.MetricsQueryRequest){
		func(r *query.MetricsQueryRequest) { r.DeviceIds = nil }, func(r *query.MetricsQueryRequest) { r.Exposes = nil },
		func(r *query.MetricsQueryRequest) { r.Limit = 0 }, func(r *query.MetricsQueryRequest) { r.Limit = 10002 },
		func(r *query.MetricsQueryRequest) { r.Aggregation = domain.AggLast }, func(r *query.MetricsQueryRequest) { r.SortDesc = true },
		func(r *query.MetricsQueryRequest) { r.Time.Lookback = "1h" }, func(r *query.MetricsQueryRequest) { r.Time.From = time.Time{} },
		func(r *query.MetricsQueryRequest) { r.Time.To = r.Time.From }, func(r *query.MetricsQueryRequest) { r.Time.To = r.Time.From.Add(32 * 24 * time.Hour) },
	}
	for i, change := range cases {
		r := historyRequest()
		change(&r)
		if services.ValidateHistory(r) == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestQueryHistoryDistinguishesEmptyAndFailed(t *testing.T) {
	e := devices.NewEntity("temperature")
	e.Type = "numeric"
	e.Unit = "°C"
	d := &devices.Device{Id: "dev1", Exposes: map[string]*devices.Entity{"temperature": e}}
	for _, failure := range []error{nil, bolt.ErrBucketNotFound, errors.New("read failed")} {
		s := services.NewQueryService(fakeMultiMetricStore{devices: []*devices.Device{d}, errorMetrics: map[string]error{"temperature": failure}})
		result, err := s.QueryHistory(context.Background(), historyRequest())
		if failure != nil && !errors.Is(failure, bolt.ErrBucketNotFound) {
			if err == nil {
				t.Fatal("read failure hidden")
			}
			continue
		}
		if err != nil || len(*result) != 1 {
			t.Fatalf("result=%v err=%v", result, err)
		}
		if (*result)[0].Values[0].Unit != "°C" {
			t.Fatal("unit lost")
		}
	}
	r := historyRequest()
	r.Limit = 0
	s := services.NewQueryService(fakeMultiMetricStore{})
	if _, err := s.QueryHistory(context.Background(), r); err == nil {
		t.Fatal("invalid query accepted")
	}
	if _, err := s.QueryHistory(context.Background(), historyRequest()); err == nil {
		t.Fatal("missing device accepted")
	}
}

type fakeRollupStore struct {
	fakeMultiMetricStore
	through   time.Time
	from      time.Time
	available bool
	queried   string
	rawCalls  int
}

func (f *fakeRollupStore) RollupThrough() (time.Time, bool) {
	return f.through, f.available
}

func (f *fakeRollupStore) RollupFrom() (time.Time, bool) {
	return f.from, !f.from.IsZero()
}

func (f *fakeRollupStore) QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]domain.ExposeResult) error {
	f.queried = resolution
	for expose, collector := range collectors {
		raw, err := domain.EncodeRollupValue(resolution, domain.RollupValue{Count: 2, Sum: 20, Min: 5, Max: 15, Last: 15})
		if err != nil {
			return err
		}
		if err := collector.Collect(domain.RollupBucketStart(from, resolution), raw); err != nil {
			return err
		}
		_ = expose
	}
	return nil
}

func (f *fakeRollupStore) QueryDevice(deviceID string, from, to time.Time, filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) (*domain.DeviceMetricsResult, error) {
	f.rawCalls++
	return f.fakeMultiMetricStore.QueryDevice(deviceID, from, to, filters, collectors)
}

func numericDevice() *devices.Device {
	entity := devices.NewEntity("temperature")
	entity.Type = "numeric"
	entity.Unit = "°C"
	return &devices.Device{Id: "dev1", Exposes: map[string]*devices.Entity{"temperature": entity}}
}

func historyRange(duration time.Duration) query.MetricsQueryRequest {
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	return query.MetricsQueryRequest{
		History: true, DeviceIds: []string{"dev1"}, Exposes: []string{"temperature"}, Limit: 10001,
		Time: domain.TimeQuery{From: to.Add(-duration), To: to},
	}
}

func TestQueryHistorySelectsResolutionAndUsesRollups(t *testing.T) {
	device := numericDevice()
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		duration   time.Duration
		requested  string
		available  bool
		want       string
		wantRollup bool
	}{
		{name: "auto month uses hours", duration: 30 * 24 * time.Hour, requested: "auto", available: true, want: domain.RollupResolutionHour, wantRollup: true},
		{name: "auto day uses minutes", duration: 24 * time.Hour, requested: "auto", available: true, want: domain.RollupResolutionMinute, wantRollup: true},
		{name: "auto short uses raw", duration: 4 * time.Hour, requested: "auto", available: true, want: "raw"},
		{name: "omitted keeps raw", duration: 30 * 24 * time.Hour, available: true, want: "raw"},
		{name: "explicit raw", duration: 30 * 24 * time.Hour, requested: "raw", available: true, want: "raw"},
		{name: "explicit hour", duration: 4 * time.Hour, requested: domain.RollupResolutionHour, available: true, want: domain.RollupResolutionHour, wantRollup: true},
		{name: "unavailable falls back", duration: 30 * 24 * time.Hour, want: "raw"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			store := &fakeRollupStore{fakeMultiMetricStore: fakeMultiMetricStore{devices: []*devices.Device{device}},
				through: to, available: testCase.available}
			service := services.NewQueryService(store)
			request := historyRange(testCase.duration)
			request.Resolution = testCase.requested
			result, err := service.QueryHistory(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if len(*result) != 1 || len((*result)[0].Values) != 1 {
				t.Fatalf("unexpected response: %+v", *result)
			}
			value := (*result)[0].Values[0].Value
			if testCase.wantRollup {
				rollup, ok := value.(*domain.RollupResult)
				if !ok {
					t.Fatalf("value is %T, want rollup result", value)
				}
				if rollup.Resolution != testCase.want || store.queried != testCase.want {
					t.Fatalf("resolution = %q / queried %q, want %q", rollup.Resolution, store.queried, testCase.want)
				}
				if len(rollup.Data) != 1 || rollup.Data[0].Count != 2 || rollup.Data[0].Value != float32(10) {
					t.Fatalf("unexpected rollup point: %+v", rollup.Data)
				}
				if store.rawCalls != 0 {
					t.Fatalf("raw path used with rollups: %d calls", store.rawCalls)
				}
			} else {
				raw, ok := value.(*domain.HistoryResult)
				if !ok {
					t.Fatalf("value is %T, want raw history result", value)
				}
				if raw.Resolution != "raw" || store.queried != "" {
					t.Fatalf("raw resolution = %q, queried %q", raw.Resolution, store.queried)
				}
			}
		})
	}
}

func TestQueryHistoryKeepsBinaryRawWhenRollupsAvailable(t *testing.T) {
	entity := devices.NewEntity("presence")
	entity.Type = "binary"
	device := &devices.Device{Id: "dev1", Exposes: map[string]*devices.Entity{"presence": entity}}
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeRollupStore{fakeMultiMetricStore: fakeMultiMetricStore{devices: []*devices.Device{device}},
		through: to, available: true}
	service := services.NewQueryService(store)
	request := historyRange(30 * 24 * time.Hour)
	request.Exposes = []string{"presence"}
	result, err := service.QueryHistory(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := (*result)[0].Values[0].Value.(*domain.HistoryResult); !ok {
		t.Fatalf("binary history used %T", (*result)[0].Values[0].Value)
	}
	if store.rawCalls != 1 || store.queried != "" {
		t.Fatalf("binary should use raw path: raw=%d rollup=%q", store.rawCalls, store.queried)
	}
}

func TestValidateHistoryRejectsUnknownResolution(t *testing.T) {
	request := historyRange(time.Hour)
	request.Resolution = "5m"
	if err := services.ValidateHistory(request); err == nil {
		t.Fatal("unknown resolution accepted")
	}
	for _, resolution := range []string{"", "auto", "raw", "1m", "1h"} {
		request.Resolution = resolution
		if err := services.ValidateHistory(request); err != nil {
			t.Fatalf("%q rejected: %v", resolution, err)
		}
	}
}

type brokenRollupStore struct {
	fakeMultiMetricStore
	through  time.Time
	failRead bool
}

func (f *brokenRollupStore) RollupThrough() (time.Time, bool) { return f.through, true }

func (f *brokenRollupStore) RollupFrom() (time.Time, bool) { return time.Time{}, false }

func (f *brokenRollupStore) QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]domain.ExposeResult) error {
	if f.failRead {
		return errors.New("rollup read failed")
	}
	return nil
}

func (f *brokenRollupStore) QueryDevice(deviceID string, from, to time.Time, filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) (*domain.DeviceMetricsResult, error) {
	return f.fakeMultiMetricStore.QueryDevice(deviceID, from, to, filters, collectors)
}

func TestQueryHistoryFallsBackToRawOnRollupReadOrEmptySeries(t *testing.T) {
	device := numericDevice()
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	for _, testCase := range []struct {
		name  string
		store *brokenRollupStore
	}{
		{name: "read error", store: &brokenRollupStore{failRead: true}},
		{name: "empty rollups", store: &brokenRollupStore{}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.store.fakeMultiMetricStore = fakeMultiMetricStore{devices: []*devices.Device{device}}
			testCase.store.through = to
			service := services.NewQueryService(testCase.store)
			request := historyRange(30 * 24 * time.Hour)
			request.Resolution = domain.RollupResolutionHour
			result, err := service.QueryHistory(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			value := (*result)[0].Values[0].Value
			raw, ok := value.(*domain.HistoryResult)
			if !ok {
				t.Fatalf("value is %T, want raw fallback", value)
			}
			if raw.Resolution != "raw" || len(raw.Data) != 1 {
				t.Fatalf("raw fallback = %+v", raw)
			}
		})
	}
}

func TestQueryHistoryToleratesTickerPhase(t *testing.T) {
	device := numericDevice()
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeRollupStore{fakeMultiMetricStore: fakeMultiMetricStore{devices: []*devices.Device{device}},
		through: to.Add(-30 * time.Second), available: true}
	service := services.NewQueryService(store)
	request := historyRange(24 * time.Hour)
	request.Resolution = "auto"
	result, err := service.QueryHistory(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := (*result)[0].Values[0].Value.(*domain.RollupResult); !ok {
		t.Fatalf("ticker phase forced raw: %T", (*result)[0].Values[0].Value)
	}
}

func TestQueryHistoryMarksRetentionCoveragePartial(t *testing.T) {
	device := numericDevice()
	to := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeRollupStore{fakeMultiMetricStore: fakeMultiMetricStore{devices: []*devices.Device{device}},
		through: to, from: to.Add(-10 * 24 * time.Hour), available: true}
	service := services.NewQueryService(store)
	request := historyRange(30 * 24 * time.Hour)
	request.Resolution = "auto"
	result, err := service.QueryHistory(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	rollup, ok := (*result)[0].Values[0].Value.(*domain.RollupResult)
	if !ok || !rollup.Partial {
		t.Fatalf("retention coverage not marked partial: %+v", (*result)[0].Values[0].Value)
	}
}
