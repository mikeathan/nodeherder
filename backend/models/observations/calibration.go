package observations

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Shared range-model defaults and validation bounds. They are asserted against
// specs/127-wireless-ble-positioning/contracts/range-vectors.json by backend and frontend tests.
const (
	// DefaultTxPowerAt1m is the default calibrated RSSI at one metre, in dBm.
	DefaultTxPowerAt1m = -59.0
	// DefaultPathLossExponent is the default indoor path-loss exponent (dimensionless).
	DefaultPathLossExponent = 2.5
	// DefaultRxOffsetDB is the default receiver correction, in dB.
	DefaultRxOffsetDB = 0.0

	// MinValidRSSI and MaxValidRSSI bound an accepted RSSI reading, in dBm.
	MinValidRSSI = -120.0
	MaxValidRSSI = -1.0

	// MinTxPowerAt1m and MaxTxPowerAt1m bound configurable 1 m reference power, in dBm.
	MinTxPowerAt1m = -90.0
	MaxTxPowerAt1m = -30.0
	// MinPathLossExponent and MaxPathLossExponent bound the configurable indoor exponent.
	MinPathLossExponent = 1.5
	MaxPathLossExponent = 5.0
	// MinRxOffsetDB and MaxRxOffsetDB bound the configurable per-receiver offset, in dB.
	MinRxOffsetDB = -30.0
	MaxRxOffsetDB = 30.0

	// RSSIJitterFloorDB is the minimum effective RSSI uncertainty, in dB.
	RSSIJitterFloorDB = 3.0
	// RSSIMaxEffectiveSigmaDB caps an outlier-heavy sample error, in dB.
	RSSIMaxEffectiveSigmaDB = 20.0
	// RangeUncertaintyK is the multiplier applied to effective RSSI sigma for an interval.
	RangeUncertaintyK = 1.5
)

// MaxCalibrationSources bounds saved per-source receiver offsets so a malformed or
// hostile settings payload cannot grow the persisted configuration without limit.
const MaxCalibrationSources = 64

// RangeCalibrationConfig is the persisted, version-tolerant wireless range configuration.
// TxPowerAt1m is calibrated RSSI at one metre in dBm, PathLossExponent is dimensionless,
// and ReceiverOffsets maps a source id to an additive correction in dB (positive means that
// receiver reads weak). Missing fields are backfilled to the shared defaults on load.
type RangeCalibrationConfig struct {
	TxPowerAt1m      float64            `json:"txPowerAt1m"`
	PathLossExponent float64            `json:"pathLossExponent"`
	ReceiverOffsets  map[string]float64 `json:"receiverOffsets,omitempty"`
}

// DefaultRangeCalibrationConfig returns the documented fallback configuration with no
// per-source overrides.
func DefaultRangeCalibrationConfig() RangeCalibrationConfig {
	return RangeCalibrationConfig{
		TxPowerAt1m:      DefaultTxPowerAt1m,
		PathLossExponent: DefaultPathLossExponent,
	}
}

// Clone returns an owned copy so callers cannot mutate persisted settings state.
func (c RangeCalibrationConfig) Clone() RangeCalibrationConfig {
	clone := c
	if c.ReceiverOffsets != nil {
		clone.ReceiverOffsets = make(map[string]float64, len(c.ReceiverOffsets))
		for id, offset := range c.ReceiverOffsets {
			clone.ReceiverOffsets[id] = offset
		}
	}
	return clone
}

// Validate rejects non-finite, out-of-bounds, oversized or malformed calibration values.
// Unknown keys are validated by length/characters and bounded count, not by source existence,
// so a saved source offset survives a temporary source disconnect.
func (c RangeCalibrationConfig) Validate() error {
	if !finiteRange(c.TxPowerAt1m) || c.TxPowerAt1m < MinTxPowerAt1m || c.TxPowerAt1m > MaxTxPowerAt1m {
		return fmt.Errorf("txPowerAt1m must be between %.1f and %.1f dBm", MinTxPowerAt1m, MaxTxPowerAt1m)
	}
	if !finiteRange(c.PathLossExponent) || c.PathLossExponent < MinPathLossExponent || c.PathLossExponent > MaxPathLossExponent {
		return fmt.Errorf("pathLossExponent must be between %.1f and %.1f", MinPathLossExponent, MaxPathLossExponent)
	}
	if len(c.ReceiverOffsets) > MaxCalibrationSources {
		return fmt.Errorf("receiverOffsets may contain at most %d entries", MaxCalibrationSources)
	}
	for id, offset := range c.ReceiverOffsets {
		if strings.TrimSpace(id) == "" || len(id) > 128 || strings.ContainsRune(id, '\x00') {
			return fmt.Errorf("receiverOffsets contains an invalid source id")
		}
		if !finiteRange(offset) || offset < MinRxOffsetDB || offset > MaxRxOffsetDB {
			return fmt.Errorf("receiver offset for %q must be between %.1f and %.1f dB", id, MinRxOffsetDB, MaxRxOffsetDB)
		}
	}
	return nil
}

// EffectiveRxOffsetDB returns the additive correction for one source, falling back to
// DefaultRxOffsetDB when that source has no saved offset.
func (c RangeCalibrationConfig) EffectiveRxOffsetDB(sourceID string) float64 {
	if offset, ok := c.ReceiverOffsets[sourceID]; ok && finiteRange(offset) {
		return offset
	}
	return DefaultRxOffsetDB
}

// SourceIDs returns the saved per-source ids in stable sorted order.
func (c RangeCalibrationConfig) SourceIDs() []string {
	ids := make([]string, 0, len(c.ReceiverOffsets))
	for id := range c.ReceiverOffsets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func finiteRange(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
