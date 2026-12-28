package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"node-herder/internal/api"
	"node-herder/internal/spatialhistory"
)

type fakeSpatialHistory struct {
	calls    int
	sessions []spatialhistory.Session
}

func (f *fakeSpatialHistory) Sessions(device string, from, to time.Time) ([]spatialhistory.Session, error) {
	f.calls++
	if device != "radar" {
		return nil, nil
	}
	if f.sessions != nil {
		return f.sessions, nil
	}
	return []spatialhistory.Session{{ID: "s1", From: from.UnixMilli(), To: to.UnixMilli(), Points: 2, Slots: []int{1}, Samples: []int64{from.UnixMilli()}}}, nil
}
func (f *fakeSpatialHistory) Points(string, string, time.Time, time.Time) ([]spatialhistory.Point, error) {
	return []spatialhistory.Point{{At: 1, Slot: 1, X: 100, Y: 200}}, nil
}
func (f *fakeSpatialHistory) Heatmap(string, time.Time, time.Time, int) ([]spatialhistory.Cell, error) {
	return []spatialhistory.Cell{{X: 0, Y: 0, Count: 2}}, nil
}

func TestSpatialHistoryHandlerRequiresDeviceAndServesModes(t *testing.T) {
	source := &fakeSpatialHistory{}
	handler := api.NewSpatialHistoryHandler(func() api.SpatialHistorySource { return source })

	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/spatial/history", nil))
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing device status = %d", missing.Code)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/spatial/history?device=radar&mode=sessions&from=1&to=2", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	// Decode into the wire shape, not the domain struct: decoding into spatialhistory.Session
	// would pass even if the `samples` json tag were renamed or dropped, because the field would
	// simply stay empty. The key must be present and carry the additive timestamps.
	var sessions []map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &sessions); err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %s err=%v", response.Body.String(), err)
	}
	var id string
	if err := json.Unmarshal(sessions[0]["id"], &id); err != nil || id != "s1" {
		t.Fatalf("id = %q err=%v", id, err)
	}
	rawSamples, ok := sessions[0]["samples"]
	if !ok {
		t.Fatalf("samples key missing from wire payload: %s", response.Body.String())
	}
	var samples []int64
	if err := json.Unmarshal(rawSamples, &samples); err != nil || len(samples) != 1 || samples[0] != 1 {
		t.Fatalf("samples = %s err=%v", rawSamples, err)
	}

	for _, mode := range []string{"points", "heatmap"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/spatial/history?device=radar&mode="+mode+"&session=s1&from=1&to=2", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d", mode, recorder.Code)
		}
	}
}

func TestSpatialHistorySessionsCapKeepsNewestInOrder(t *testing.T) {
	const total = 501
	sessions := make([]spatialhistory.Session, 0, total)
	for index := 0; index < total; index++ {
		sessions = append(sessions, spatialhistory.Session{
			ID: fmt.Sprintf("s%03d", index), From: int64(index), To: int64(index), Points: 1, Slots: []int{1},
		})
	}
	source := &fakeSpatialHistory{sessions: sessions}
	handler := api.NewSpatialHistoryHandler(func() api.SpatialHistorySource { return source })
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/spatial/history?device=radar&mode=sessions&from=0&to=999", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var body []spatialhistory.Session
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body) != 500 {
		t.Fatalf("len = %d, want 500", len(body))
	}
	if body[0].ID != "s001" || body[len(body)-1].ID != "s500" {
		t.Fatalf("range = %s..%s, want s001..s500 (newest kept, chronological order)", body[0].ID, body[len(body)-1].ID)
	}
}
