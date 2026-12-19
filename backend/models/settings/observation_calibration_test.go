package settings_test

import (
	"errors"
	"testing"

	observationsmodel "node-herder/models/observations"
	"node-herder/models/settings"
)

func TestObservationCalibrationDefaultsAndRoundTrip(t *testing.T) {
	cache, repo := observationCache(t)

	initial := cache.ObservationCalibration()
	defaults := observationsmodel.DefaultRangeCalibrationConfig()
	if initial.TxPowerAt1m != defaults.TxPowerAt1m ||
		initial.PathLossExponent != defaults.PathLossExponent ||
		initial.ReceiverOffsets != nil {
		t.Fatalf("initial calibration = %+v, want defaults %+v", initial, defaults)
	}

	saved, err := cache.SaveObservationCalibration(observationsmodel.RangeCalibrationConfig{
		TxPowerAt1m:      -64,
		PathLossExponent: 2.8,
		ReceiverOffsets:  map[string]float64{"hall-proxy": 3.5},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.TxPowerAt1m != -64 || saved.PathLossExponent != 2.8 || saved.ReceiverOffsets["hall-proxy"] != 3.5 {
		t.Fatalf("saved = %+v", saved)
	}

	// The returned value and cache reads are owned copies.
	saved.ReceiverOffsets["hall-proxy"] = 99
	read := cache.ObservationCalibration()
	if read.ReceiverOffsets["hall-proxy"] != 3.5 {
		t.Fatalf("caller mutated persisted offsets: %+v", read)
	}
	if repo.config == nil || repo.config.Hub.Observation == nil || repo.config.Hub.Observation.TxPowerAt1m != -64 {
		t.Fatalf("persisted config = %+v, want saved observation calibration", repo.config)
	}

	// Rebuilding the cache from the persisted config keeps the saved calibration.
	restarted, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatalf("reload cache: %v", err)
	}
	reloaded := restarted.ObservationCalibration()
	if reloaded.TxPowerAt1m != -64 || reloaded.PathLossExponent != 2.8 || reloaded.ReceiverOffsets["hall-proxy"] != 3.5 {
		t.Fatalf("reloaded calibration = %+v, want saved values", reloaded)
	}

	reset, err := cache.ResetObservationCalibration()
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if reset.TxPowerAt1m != defaults.TxPowerAt1m || reset.PathLossExponent != defaults.PathLossExponent || reset.ReceiverOffsets != nil {
		t.Fatalf("reset = %+v, want defaults", reset)
	}
}

func TestObservationCalibrationValidationAndStorageFailure(t *testing.T) {
	cache, repo := observationCache(t)
	cases := []struct {
		name        string
		calibration observationsmodel.RangeCalibrationConfig
	}{
		{"tx power too strong", observationsmodel.RangeCalibrationConfig{TxPowerAt1m: 0, PathLossExponent: 2.5}},
		{"path loss out of range", observationsmodel.RangeCalibrationConfig{TxPowerAt1m: -59, PathLossExponent: 0.5}},
		{"offset out of range", observationsmodel.RangeCalibrationConfig{
			TxPowerAt1m: -59, PathLossExponent: 2.5, ReceiverOffsets: map[string]float64{"a": 99},
		}},
		{"blank source id", observationsmodel.RangeCalibrationConfig{
			TxPowerAt1m: -59, PathLossExponent: 2.5, ReceiverOffsets: map[string]float64{"": 1},
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := cache.SaveObservationCalibration(test.calibration); !errors.Is(err, settings.ErrInvalidObservationCalibration) {
				t.Fatalf("err = %v, want ErrInvalidObservationCalibration", err)
			}
		})
	}

	repo.fail = true
	_, err := cache.SaveObservationCalibration(observationsmodel.RangeCalibrationConfig{TxPowerAt1m: -60, PathLossExponent: 2.3})
	if err == nil {
		t.Fatal("storage failure was concealed")
	}
	if got := cache.ObservationCalibration(); got.TxPowerAt1m != observationsmodel.DefaultTxPowerAt1m {
		t.Fatalf("active calibration = %+v, want unchanged defaults after failed save", got)
	}
}

func TestObservationCalibrationInvalidLegacyConfigFallsBackToDefaults(t *testing.T) {
	config := settings.NewAppConfig()
	config.Hub.Observation = &observationsmodel.RangeCalibrationConfig{TxPowerAt1m: 0, PathLossExponent: 0}
	repo := &observationRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	got := cache.ObservationCalibration()
	if got.TxPowerAt1m != observationsmodel.DefaultTxPowerAt1m || got.PathLossExponent != observationsmodel.DefaultPathLossExponent {
		t.Fatalf("calibration = %+v, want defaults after invalid legacy record", got)
	}
}
