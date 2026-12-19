package settings

// This file persists the validated wireless range calibration. It follows the same
// copy-before-save pattern as Home and observation triage: build a candidate config, persist it,
// then publish the new value while preserving the shared AppConfig pointer.

import (
	"errors"
	"fmt"

	observationsmodel "node-herder/models/observations"
)

// ErrInvalidObservationCalibration wraps validation failures so handlers can return a bounded
// user-facing message without exposing implementation details.
var ErrInvalidObservationCalibration = errors.New("invalid observation calibration")

// ObservationCalibration returns an owned copy of the persisted range calibration, falling back
// to shared defaults when a legacy record has none.
func (s *AppConfigCache) ObservationCalibration() observationsmodel.RangeCalibrationConfig {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig.Hub == nil || s.appConfig.Hub.Observation == nil {
		return observationsmodel.DefaultRangeCalibrationConfig()
	}
	return s.appConfig.Hub.Observation.Clone()
}

// SaveObservationCalibration validates and persists one calibration triple. Invalid input leaves
// the previous active calibration unchanged.
func (s *AppConfigCache) SaveObservationCalibration(
	calibration observationsmodel.RangeCalibrationConfig,
) (observationsmodel.RangeCalibrationConfig, error) {
	if err := calibration.Validate(); err != nil {
		return observationsmodel.RangeCalibrationConfig{}, fmt.Errorf("%w: %v", ErrInvalidObservationCalibration, err)
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	next := calibration.Clone()
	if len(next.ReceiverOffsets) == 0 {
		next.ReceiverOffsets = nil
	}
	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.Hub.Observation = &next
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		return observationsmodel.RangeCalibrationConfig{}, err
	}
	s.appConfig.Hub = candidate.Hub
	return next.Clone(), nil
}

// ResetObservationCalibration restores the shared defaults and persists them.
func (s *AppConfigCache) ResetObservationCalibration() (observationsmodel.RangeCalibrationConfig, error) {
	return s.SaveObservationCalibration(observationsmodel.DefaultRangeCalibrationConfig())
}
