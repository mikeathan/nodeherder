package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/ratelimiter"
	"node-herder/models/settings"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeEnergyTariffStore struct {
	mu      sync.Mutex
	saved   *settings.EnergyTariffConfig
	saves   int
	failErr error
}

func (f *fakeEnergyTariffStore) SaveEnergyTariff(config *settings.EnergyTariffConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return f.failErr
	}
	if config == nil {
		f.saved = nil
	} else {
		f.saved = config.Clone()
	}
	f.saves++
	return nil
}

func (f *fakeEnergyTariffStore) LoadEnergyTariff() *settings.EnergyTariffConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saved.Clone()
}

func energyTariffHarness() (*EnergyTariffMaintenance, *fakeEnergyTariffStore, *int) {
	store := &fakeEnergyTariffStore{}
	broadcasts := 0
	maintenance := &EnergyTariffMaintenance{
		Config:               store,
		BroadcastConvergence: func() { broadcasts++ },
	}
	return maintenance, store, &broadcasts
}

func TestEnergyTariffSaveHandlerPersistsAndEchoesNormalized(t *testing.T) {
	maintenance, store, broadcasts := energyTariffHarness()
	body := `{"currency":"GBP","unitRate":0.3211,"standingChargePerDay":0.6159,"bands":[{"days":[1,7],"start":"00:30","end":"04:30","rate":0.075}],"source":{"kind":"manual","label":"Manual"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/system/energy-tariff", strings.NewReader(body))
	rec := httptest.NewRecorder()
	NewEnergyTariffSaveHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var saved settings.EnergyTariffConfig
	decodeJSON(t, rec, &saved)
	if saved.Currency != "GBP" || saved.Source.Label != "Manual" || len(saved.Bands) != 1 || saved.Bands[0].Rate != 0.075 {
		t.Fatalf("echoed tariff = %+v, want saved manual tariff", saved)
	}
	if store.saves != 1 || *broadcasts != 1 {
		t.Fatalf("saves/broadcasts = %d/%d, want 1/1", store.saves, *broadcasts)
	}
}

func TestEnergyTariffSaveHandlerRejectsInvalidBodiesWithoutSaving(t *testing.T) {
	maintenance, store, broadcasts := energyTariffHarness()
	cases := []string{
		`{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"}} trailing`,
		`{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"}}{"x":1}`,
		`{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"},"unknown":true}`,
		`{"currency":"GBP","unitRate":-0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"}}`,
		`{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"},"bands":[{"days":[1],"start":"01:00","end":"02:00","rate":0.1},{"days":[1],"start":"01:30","end":"03:00","rate":0.2}]}`,
		`{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"uk-price-cap","label":"Cap","region":"london","paymentMethod":"direct_debit"}}`,
		`{`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/system/energy-tariff", strings.NewReader(body))
		rec := httptest.NewRecorder()
		NewEnergyTariffSaveHandler(maintenance, nil)(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, rec.Code)
		}
		var payload map[string]string
		decodeJSON(t, rec, &payload)
		if payload["error"] != "invalid_energy_tariff" {
			t.Fatalf("body %s: error = %q", body, payload["error"])
		}
	}
	if store.saves != 0 || *broadcasts != 0 {
		t.Fatalf("invalid requests saved/broadcast: %d/%d", store.saves, *broadcasts)
	}
}

func TestEnergyTariffSaveHandlerFailureAndUnavailable(t *testing.T) {
	maintenance, store, broadcasts := energyTariffHarness()
	store.failErr = errors.New("disk full")
	body := `{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/system/energy-tariff", strings.NewReader(body))
	rec := httptest.NewRecorder()
	NewEnergyTariffSaveHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusInternalServerError || *broadcasts != 0 {
		t.Fatalf("save failure status/broadcasts = %d/%d", rec.Code, *broadcasts)
	}
	rec = httptest.NewRecorder()
	unavailableReq := httptest.NewRequest(http.MethodPost, "/api/system/energy-tariff", strings.NewReader(body))
	NewEnergyTariffSaveHandler(nil, nil)(rec, unavailableReq)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503", rec.Code)
	}
}

func TestEnergyTariffSaveHandlerRateLimited(t *testing.T) {
	maintenance, store, _ := energyTariffHarness()
	limiter := ratelimiter.NewWindowRateLimiter(1, time.Minute)
	body := `{"currency":"GBP","unitRate":0.3,"standingChargePerDay":0.5,"source":{"kind":"manual"}}`
	for attempt, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodPost, "/api/system/energy-tariff", strings.NewReader(body))
		rec := httptest.NewRecorder()
		NewEnergyTariffSaveHandler(maintenance, limiter)(rec, req)
		if rec.Code != want {
			t.Fatalf("attempt %d status = %d, want %d", attempt+1, rec.Code, want)
		}
	}
	if store.saves != 1 {
		t.Fatalf("limited request saved %d times, want 1", store.saves)
	}
}

func TestEnergyTariffDeleteHandlerClearsAndBroadcasts(t *testing.T) {
	maintenance, store, broadcasts := energyTariffHarness()
	store.saved = &settings.EnergyTariffConfig{
		Currency: "GBP", UnitRate: 0.3, StandingChargePerDay: 0.5,
		Source: settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceManual, Label: "Manual"},
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/system/energy-tariff", nil)
	rec := httptest.NewRecorder()
	NewEnergyTariffDeleteHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", rec.Code, rec.Body.String())
	}
	if store.saved != nil || store.saves != 1 || *broadcasts != 1 {
		t.Fatalf("delete result saved=%+v saves=%d broadcasts=%d", store.saved, store.saves, *broadcasts)
	}
	rec = httptest.NewRecorder()
	NewEnergyTariffDeleteHandler(nil, nil)(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable delete status = %d, want 503", rec.Code)
	}
}
