package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"node-herder/internal/ratelimiter"
	"node-herder/models/settings"
	"node-herder/utils"
)

const maxEnergyTariffBodyBytes = 16 << 10

// EnergyTariffMaintenance bundles the protected energy-tariff routes with the settings
// cache and an optional convergence broadcast. A nil Config or nil receiver answers a
// bounded 503 instead of panicking, matching the notification maintenance bundle.
type EnergyTariffMaintenance struct {
	Config interface {
		SaveEnergyTariff(*settings.EnergyTariffConfig) error
		LoadEnergyTariff() *settings.EnergyTariffConfig
	}
	// BroadcastConvergence pushes the saved appConfig to every connected session so
	// other tabs and the Power lens observe the change. Nil keeps the handler HTTP-only.
	BroadcastConvergence func()
}

// NewEnergyTariffSaveHandler serves POST /api/system/energy-tariff. The request is a
// bounded, strict JSON tariff object; validation happens before persistence, and the
// saved normalized tariff is echoed on 200. Failures use bounded categories only.
func NewEnergyTariffSaveHandler(m *EnergyTariffMaintenance, limiter *ratelimiter.WindowRateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeEnergyTariffError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		var request settings.EnergyTariffConfig
		r.Body = http.MaxBytesReader(w, r.Body, maxEnergyTariffBodyBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeEnergyTariffError(w, http.StatusBadRequest, "invalid_energy_tariff")
			return
		}
		// Reject a second JSON value or trailing garbage so one request cannot hide a
		// second tariff behind the first.
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			writeEnergyTariffError(w, http.StatusBadRequest, "invalid_energy_tariff")
			return
		}
		if err := settings.ValidateEnergyTariff(&request); err != nil {
			writeEnergyTariffError(w, http.StatusBadRequest, "invalid_energy_tariff")
			return
		}
		if m == nil || m.Config == nil {
			writeEnergyTariffError(w, http.StatusServiceUnavailable, "energy_tariff_unavailable")
			return
		}
		if err := m.Config.SaveEnergyTariff(&request); err != nil {
			utils.LogErrorf("energy tariff save failed: %v", err)
			writeEnergyTariffError(w, http.StatusInternalServerError, "energy_tariff_save_failed")
			return
		}
		if m.BroadcastConvergence != nil {
			m.BroadcastConvergence()
		}
		saved := m.Config.LoadEnergyTariff()
		if saved == nil {
			writeEnergyTariffError(w, http.StatusInternalServerError, "energy_tariff_save_failed")
			return
		}
		writeEnergyTariffJSON(w, http.StatusOK, saved)
	}
}

// NewEnergyTariffDeleteHandler serves DELETE /api/system/energy-tariff. It clears the
// saved tariff, broadcasts the updated app config and answers 204. The route is
// protected and rate-limited like the save handler.
func NewEnergyTariffDeleteHandler(m *EnergyTariffMaintenance, limiter *ratelimiter.WindowRateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeEnergyTariffError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		if m == nil || m.Config == nil {
			writeEnergyTariffError(w, http.StatusServiceUnavailable, "energy_tariff_unavailable")
			return
		}
		if err := m.Config.SaveEnergyTariff(nil); err != nil {
			utils.LogErrorf("energy tariff clear failed: %v", err)
			writeEnergyTariffError(w, http.StatusInternalServerError, "energy_tariff_save_failed")
			return
		}
		if m.BroadcastConvergence != nil {
			m.BroadcastConvergence()
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeEnergyTariffJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeEnergyTariffError(w http.ResponseWriter, status int, category string) {
	writeEnergyTariffJSON(w, status, map[string]string{"error": category})
}
