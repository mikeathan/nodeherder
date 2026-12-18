package observations

import "math"

// Range model defaults and validation bounds are shared with the browser by
// specs/127-wireless-ble-positioning/contracts/range-vectors.json.
const (
	// DefaultTxPowerAt1m is the default calibrated RSSI at one metre, in dBm.
	DefaultTxPowerAt1m = -59.0
	// DefaultPathLossExponent is the default indoor path-loss exponent (dimensionless).
	DefaultPathLossExponent = 2.5
	// DefaultRxOffsetDB is the default per-receiver RSSI correction, in dB.
	DefaultRxOffsetDB = 0.0

	// MinValidRSSI and MaxValidRSSI bound an accepted RSSI reading, in dBm.
	// Zero is excluded because existing sources use it to mean "not measured".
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

// RangeCalibration is the validated input to the log-distance range model.
// TxPowerAt1m is RSSI at one metre in dBm, PathLossExponent is dimensionless,
// and RxOffsetDB is added to each reading (positive means the receiver reads weak).
type RangeCalibration struct {
	TxPowerAt1m      float64
	PathLossExponent float64
	RxOffsetDB       float64
}

// DefaultRangeCalibration returns the documented fallback calibration.
func DefaultRangeCalibration() RangeCalibration {
	return RangeCalibration{
		TxPowerAt1m:      DefaultTxPowerAt1m,
		PathLossExponent: DefaultPathLossExponent,
		RxOffsetDB:       DefaultRxOffsetDB,
	}
}

// Valid reports whether the calibration values are finite and within supported bounds.
func (c RangeCalibration) Valid() bool {
	return finite(c.TxPowerAt1m) && c.TxPowerAt1m >= MinTxPowerAt1m && c.TxPowerAt1m <= MaxTxPowerAt1m &&
		finite(c.PathLossExponent) && c.PathLossExponent >= MinPathLossExponent &&
		c.PathLossExponent <= MaxPathLossExponent &&
		finite(c.RxOffsetDB) && c.RxOffsetDB >= MinRxOffsetDB && c.RxOffsetDB <= MaxRxOffsetDB
}

// ValidRSSI reports whether value is a measurable RSSI in dBm, excluding the zero
// sentinel and out-of-range protocol values.
func ValidRSSI(value float64) bool {
	return finite(value) && value >= MinValidRSSI && value <= MaxValidRSSI && value != 0
}

// EstimateDistanceMetres converts an RSSI reading to a log-distance estimate in metres.
// It returns ok=false for an invalid reading or incoherent calibration; distance is
// never returned as zero or NaN.
func EstimateDistanceMetres(rssi float64, calibration RangeCalibration) (distance float64, ok bool) {
	if !ValidRSSI(rssi) || !calibration.Valid() {
		return 0, false
	}
	return distanceFromNormalized(rssi+calibration.RxOffsetDB, calibration)
}

// distanceFromNormalized applies the calibrated path-loss equation to an already
// offset-adjusted RSSI. The caller validates reading and calibration bounds.
func distanceFromNormalized(normalizedRSSI float64, calibration RangeCalibration) (float64, bool) {
	exponent := (calibration.TxPowerAt1m - normalizedRSSI) / (10 * calibration.PathLossExponent)
	if !finite(exponent) {
		return 0, false
	}
	distance := math.Pow(10, exponent)
	if !finite(distance) || distance <= 0 {
		return 0, false
	}
	return distance, true
}

// EstimateIntervalMetres returns the lower and upper log-distance bounds for
// rssi ± k*sigmaDB. A stronger signal maps to the lower distance, so the lower bound
// uses the stronger end and the upper bound uses the weaker end. Inputs are validated
// by the base reading/calibration; sigmaDB must be finite and non-negative and k positive.
func EstimateIntervalMetres(
	rssi, sigmaDB, k float64,
	calibration RangeCalibration,
) (minMetres, maxMetres float64, ok bool) {
	if !ValidRSSI(rssi) || !calibration.Valid() || !finite(sigmaDB) || sigmaDB < 0 || !finite(k) || k <= 0 {
		return 0, 0, false
	}
	normalized := rssi + calibration.RxOffsetDB
	stronger := normalized + k*sigmaDB
	weaker := normalized - k*sigmaDB
	minMetres, ok = distanceFromNormalized(stronger, calibration)
	if !ok {
		return 0, 0, false
	}
	maxMetres, ok = distanceFromNormalized(weaker, calibration)
	if !ok || minMetres > maxMetres {
		return 0, 0, false
	}
	return minMetres, maxMetres, true
}

// EffectiveRSSISigma combines observed dispersion with sample count, clamped between
// the jitter floor and RSSIMaxEffectiveSigmaDB. Non-positive sample counts or invalid
// dispersion use the floor.
func EffectiveRSSISigma(dispersionDB float64, samples int) float64 {
	if samples < 1 || !finite(dispersionDB) || dispersionDB <= 0 {
		return RSSIJitterFloorDB
	}
	sampleSigma := dispersionDB / math.Sqrt(float64(samples))
	if !finite(sampleSigma) || sampleSigma < RSSIJitterFloorDB {
		return RSSIJitterFloorDB
	}
	if sampleSigma > RSSIMaxEffectiveSigmaDB {
		return RSSIMaxEffectiveSigmaDB
	}
	return sampleSigma
}

// DerivePathLossExponent solves n from median RSSI at 1 m and a second known distance.
// A second distance must be strictly greater than 1 m and the second median must be
// weaker than the first; the result must lie inside the supported exponent bounds.
func DerivePathLossExponent(rssiAt1m, rssiAtSecond, secondDistanceMetres float64) (exponent float64, ok bool) {
	if !ValidRSSI(rssiAt1m) || !ValidRSSI(rssiAtSecond) ||
		!finite(secondDistanceMetres) || secondDistanceMetres <= 1 ||
		rssiAtSecond >= rssiAt1m {
		return 0, false
	}
	denominator := 10 * math.Log10(secondDistanceMetres)
	if !finite(denominator) || denominator <= 0 {
		return 0, false
	}
	exponent = (rssiAt1m - rssiAtSecond) / denominator
	if !finite(exponent) || exponent < MinPathLossExponent || exponent > MaxPathLossExponent {
		return 0, false
	}
	return exponent, true
}

// DeriveReceiverOffsetDB returns the additive correction for a receiver, given the
// reference receiver and this receiver's smoothed RSSI at the same distance. Positive
// means this receiver reads weak and needs a positive correction.
func DeriveReceiverOffsetDB(referenceRSSI, receiverRSSI float64) (offsetDB float64, ok bool) {
	if !ValidRSSI(referenceRSSI) || !ValidRSSI(receiverRSSI) {
		return 0, false
	}
	offsetDB = referenceRSSI - receiverRSSI
	if !finite(offsetDB) || offsetDB < MinRxOffsetDB || offsetDB > MaxRxOffsetDB {
		return 0, false
	}
	return offsetDB, true
}

// finite reports whether value is neither NaN nor an infinity.
func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
