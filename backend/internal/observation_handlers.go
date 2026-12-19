package hub

// This file wires observation triage actions onto the existing WebSocket hub. Payloads arrive
// from the browser, so they are validated here before changing persisted state (NH-03).

import (
	"errors"
	"math"
	"strings"

	"node-herder/internal/ws"
	model "node-herder/models/observations"
	"node-herder/models/settings"
)

// maxObservationLabelRunes bounds an operator-supplied display label.
const maxObservationLabelRunes = 120

// observationIdentityRequest is the validated form of a triage action payload.
type observationIdentityRequest struct {
	key      string
	decision settings.ObservationDecision
	label    *string
}

// registerObservationHandlers binds the triage actions. The cache is the same instance the
// observation service reads, so a saved decision takes effect on the next snapshot.
func registerObservationHandlers(hub ws.EventHub, cache *settings.AppConfigCache) {
	if hub == nil || cache == nil {
		return
	}
	hub.OnSaveObservationIdentity(func(payload interface{}) error {
		request, err := parseObservationIdentityRequest(payload)
		if err != nil {
			return err
		}
		existing, ok := cache.ObservationIdentities()[request.key]
		var previous *settings.ObservationIdentity
		if ok {
			previous = &existing
		}
		return cache.SaveObservationIdentity(request.key, settings.ObservationIdentity{
			Decision: request.decision,
			Label:    resolveObservationLabel(request.label, previous),
		})
	})
	hub.OnDeleteObservationIdentity(func(payload interface{}) error {
		key, err := observationIdentityKey(payload)
		if err != nil {
			return err
		}
		return cache.DeleteObservationIdentity(key)
	})
	hub.OnSaveObservationCalibration(func(payload interface{}) error {
		calibration, err := parseObservationCalibration(payload)
		if err != nil {
			return err
		}
		_, err = cache.SaveObservationCalibration(calibration)
		return err
	})
	hub.OnResetObservationCalibration(func() error {
		_, err := cache.ResetObservationCalibration()
		return err
	})
}

// parseObservationCalibration validates the browser calibration payload before persistence.
// Required numeric fields must be present and finite; receiver offsets are an optional object
// of source-id strings to finite numbers. Bounds are enforced by the model validator so the
// handler boundary and persisted record share one contract.
func parseObservationCalibration(payload interface{}) (model.RangeCalibrationConfig, error) {
	fields, ok := payload.(map[string]interface{})
	if !ok {
		return model.RangeCalibrationConfig{}, errors.New("invalid observation calibration payload")
	}
	txPower, ok := fields["txPowerAt1m"].(float64)
	if !ok || math.IsNaN(txPower) || math.IsInf(txPower, 0) {
		return model.RangeCalibrationConfig{}, errors.New("txPowerAt1m must be a number")
	}
	pathLoss, ok := fields["pathLossExponent"].(float64)
	if !ok || math.IsNaN(pathLoss) || math.IsInf(pathLoss, 0) {
		return model.RangeCalibrationConfig{}, errors.New("pathLossExponent must be a number")
	}
	calibration := model.RangeCalibrationConfig{
		TxPowerAt1m:      txPower,
		PathLossExponent: pathLoss,
	}
	rawOffsets, present := fields["receiverOffsets"]
	if present && rawOffsets != nil {
		offsets, ok := rawOffsets.(map[string]interface{})
		if !ok {
			return model.RangeCalibrationConfig{}, errors.New("receiverOffsets must be an object")
		}
		if len(offsets) > model.MaxCalibrationSources {
			return model.RangeCalibrationConfig{}, errors.New("too many receiver offsets")
		}
		calibration.ReceiverOffsets = make(map[string]float64, len(offsets))
		for id, raw := range offsets {
			offset, ok := raw.(float64)
			if !ok || math.IsNaN(offset) || math.IsInf(offset, 0) {
				return model.RangeCalibrationConfig{}, errors.New("receiver offset must be a number")
			}
			calibration.ReceiverOffsets[id] = offset
		}
	}
	if err := calibration.Validate(); err != nil {
		return model.RangeCalibrationConfig{}, err
	}
	return calibration, nil
}

// parseObservationIdentityRequest validates one save payload. An absent decision is rejected
// rather than defaulted, because the browser must state the intent it is persisting.
func parseObservationIdentityRequest(payload interface{}) (observationIdentityRequest, error) {
	fields, ok := payload.(map[string]interface{})
	if !ok {
		return observationIdentityRequest{}, errors.New("invalid observation identity payload")
	}
	key, err := observationIdentityKey(fields)
	if err != nil {
		return observationIdentityRequest{}, err
	}
	rawDecision, _ := fields["decision"].(string)
	decision := settings.ObservationDecision(rawDecision)
	if !settings.ValidObservationDecision(decision) {
		return observationIdentityRequest{}, errors.New("invalid observation decision")
	}
	var label *string
	if raw, ok := fields["label"].(string); ok {
		trimmed := strings.TrimSpace(raw)
		if len([]rune(trimmed)) > maxObservationLabelRunes {
			return observationIdentityRequest{}, errors.New("observation label is too long")
		}
		label = &trimmed
	} else if _, present := fields["label"]; present && fields["label"] != nil {
		return observationIdentityRequest{}, errors.New("observation label must be text")
	}
	return observationIdentityRequest{key: key, decision: decision, label: label}, nil
}

// resolveObservationLabel applies an explicit label (including explicit empty) when supplied,
// otherwise preserves the operator's existing saved label for triage-only updates.
func resolveObservationLabel(requested *string, existing *settings.ObservationIdentity) string {
	if requested != nil {
		return *requested
	}
	if existing != nil {
		return existing.Label
	}
	return ""
}

// observationIdentityKey extracts the opaque identity key from a payload.
func observationIdentityKey(payload interface{}) (string, error) {
	fields, ok := payload.(map[string]interface{})
	if !ok {
		return "", errors.New("invalid observation identity payload")
	}
	key, _ := fields["key"].(string)
	if key == "" || len(key) > 256 || strings.ContainsRune(key, '\x00') {
		return "", errors.New("invalid observation identity key")
	}
	return key, nil
}
