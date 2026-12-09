package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"node-herder/internal/hublocation"
)

type fakeLocationSearcher struct {
	places []hublocation.Place
	err    error
}

func (f fakeLocationSearcher) Search(ctx context.Context, query string) ([]hublocation.Place, error) {
	return f.places, f.err
}

func TestLocationSearchHandlerSuccess(t *testing.T) {
	handler := NewLocationSearchHandler(nil, fakeLocationSearcher{
		places: []hublocation.Place{{Label: "Sheffield, England", Latitude: 53.38, Longitude: -1.47}},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/system/hub/location/search", strings.NewReader(`{"query":"Sheffield"}`))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var response LocationSearchResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if len(response.Places) != 1 || response.Places[0].Label != "Sheffield, England" {
		t.Fatalf("response = %+v", response)
	}
}

func TestLocationSearchHandlerBoundedErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		body    string
		status  int
		code    string
	}{
		{"malformed json", NewLocationSearchHandler(nil, fakeLocationSearcher{}), `{`, http.StatusBadRequest, "invalid_query"},
		{"unknown field", NewLocationSearchHandler(nil, fakeLocationSearcher{}), `{"query":"x","extra":1}`, http.StatusBadRequest, "invalid_query"},
		{"invalid query", NewLocationSearchHandler(nil, fakeLocationSearcher{err: hublocation.ErrInvalidQuery}), `{"query":"a"}`, http.StatusBadRequest, "invalid_query"},
		{"upstream unavailable", NewLocationSearchHandler(nil, fakeLocationSearcher{err: errors.New("dial tcp secret-host: connection refused")}), `{"query":"Sheffield"}`, http.StatusBadGateway, "location_search_unavailable"},
		{"searcher absent", NewLocationSearchHandler(nil, nil), `{"query":"Sheffield"}`, http.StatusServiceUnavailable, "location_search_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/system/hub/location/search", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			tc.handler(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.status, rec.Body.String())
			}
			var decoded map[string]string
			if err := json.NewDecoder(rec.Body).Decode(&decoded); err != nil {
				t.Fatal(err)
			}
			if decoded["error"] != tc.code {
				t.Fatalf("error = %q, want %q", decoded["error"], tc.code)
			}
			if strings.Contains(rec.Body.String(), "secret-host") {
				t.Fatal("response leaked upstream error detail")
			}
		})
	}
}
