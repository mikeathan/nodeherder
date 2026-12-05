package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeReadinessAcceptsOnlyOK(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   bool
	}{
		{"ready", http.StatusOK, true},
		{"degraded", http.StatusServiceUnavailable, false},
		{"redirect", http.StatusFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/readyz" {
					t.Errorf("path = %q, want /readyz", r.URL.Path)
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			err := probeReadiness(&http.Client{Timeout: time.Second}, server.URL+"/readyz")
			if tc.want && err != nil {
				t.Fatalf("probe failed: %v", err)
			}
			if !tc.want && err == nil {
				t.Fatal("probe accepted a non-ready response")
			}
		})
	}
}

func TestProbeReadinessDoesNotFollowRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	if err := probeReadiness(newHealthcheckClient(), server.URL+"/readyz"); err == nil {
		t.Fatal("probe followed a redirect to a 200 page")
	}
}

func TestProbeReadinessReportsTransportFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	if err := probeReadiness(&http.Client{Timeout: 100 * time.Millisecond}, url+"/readyz"); err == nil {
		t.Fatal("probe accepted a closed listener")
	}
}
