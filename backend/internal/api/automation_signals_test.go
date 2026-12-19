package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"node-herder/internal/auth"
	"node-herder/internal/integrations"
	model "node-herder/models/integrations"
)

type automationSignalsFixture struct {
	catalog integrations.SignalCatalogDTO
	err     error
}

func (f *automationSignalsFixture) SignalCatalog() (integrations.SignalCatalogDTO, error) {
	return f.catalog, f.err
}

func automationSignalsRouter(t *testing.T, catalog AutomationSignalCatalog) (*Router, string) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "automation-signals-test")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	router.UseProtected(auth.Auth(jwt, nil))
	router.GET("/api/automations/integration-signals", NewAutomationSignalsHandler(catalog))
	return router, token
}

func TestAutomationSignalsHandlerAuthorizationAndPayload(t *testing.T) {
	catalog := &automationSignalsFixture{catalog: integrations.SignalCatalogDTO{Instances: []integrations.SignalInstanceDTO{{
		ID: "inst-air", Name: "Home air", ProviderKey: "air_quality/open_meteo",
		Capability: model.AirQualityCapability, Enabled: true, Status: "ready", Freshness: "fresh",
		Signals: []integrations.SignalDTO{{
			ID: "category", Label: "Air quality category", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{{Value: "poor", Label: "Poor"}}, Available: true,
			Value: &model.SignalValue{Kind: model.SignalKindEnum, Text: "poor"},
		}},
	}}}}
	router, token := automationSignalsRouter(t, catalog)
	request := func(auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/automations/integration-signals", nil)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := request(""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", rec.Code)
	}
	rec := request(token)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("catalog response = %d %q %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
	var decoded integrations.SignalCatalogDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Instances) != 1 || decoded.Instances[0].ID != "inst-air" ||
		len(decoded.Instances[0].Signals) != 1 || decoded.Instances[0].Signals[0].Value == nil ||
		decoded.Instances[0].Signals[0].Value.Text != "poor" {
		t.Fatalf("catalog payload = %+v", decoded)
	}
	body := rec.Body.String()
	for _, forbidden := range []string{"token", "credential", "secret", "password", "raw", "instance_id"} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Fatalf("catalog leaked %q: %s", forbidden, body)
		}
	}
}

func TestAutomationSignalsHandlerUnavailable(t *testing.T) {
	for _, catalog := range []AutomationSignalCatalog{
		nil,
		&automationSignalsFixture{err: errors.New("private storage path")},
	} {
		router, token := automationSignalsRouter(t, catalog)
		req := httptest.NewRequest(http.MethodGet, "/api/automations/integration-signals", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("unavailable status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "private storage path") {
			t.Fatalf("handler exposed internal error: %s", rec.Body.String())
		}
	}
}
