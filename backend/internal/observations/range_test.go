package observations

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"
)

type rangeVectors struct {
	Limits           rangeLimits       `json:"limits"`
	Defaults         rangeDefaults     `json:"defaults"`
	DistanceCases    []distanceCase    `json:"distanceCases"`
	BoundaryCases    []distanceCase    `json:"boundaryCases"`
	InvalidCases     []invalidCase     `json:"invalidCases"`
	IntervalCases    []intervalCase    `json:"intervalCases"`
	SigmaCases       []sigmaCase       `json:"sigmaCases"`
	CalibrationCases []calibrationCase `json:"calibrationCases"`
	OffsetCases      []offsetCase      `json:"offsetCases"`
}

type rangeLimits struct {
	MinRSSI             float64 `json:"minRssi"`
	MaxRSSI             float64 `json:"maxRssi"`
	MinTxPowerAt1m      float64 `json:"minTxPowerAt1m"`
	MaxTxPowerAt1m      float64 `json:"maxTxPowerAt1m"`
	MinPathLossExponent float64 `json:"minPathLossExponent"`
	MaxPathLossExponent float64 `json:"maxPathLossExponent"`
	MinRxOffsetDb       float64 `json:"minRxOffsetDb"`
	MaxRxOffsetDb       float64 `json:"maxRxOffsetDb"`
	JitterFloorDb       float64 `json:"jitterFloorDb"`
	MaxEffectiveSigmaDb float64 `json:"maxEffectiveSigmaDb"`
	UncertaintyK        float64 `json:"uncertaintyK"`
	WindowSampleLimit   int     `json:"windowSampleLimit"`
	StaleHorizonSeconds int     `json:"staleHorizonSeconds"`
	MinSamplesForRange  int     `json:"minSamplesForRange"`
}

type rangeDefaults struct {
	TxPowerAt1m      float64 `json:"txPowerAt1m"`
	PathLossExponent float64 `json:"pathLossExponent"`
	RxOffsetDb       float64 `json:"rxOffsetDb"`
}

type distanceCase struct {
	Name             string  `json:"name"`
	RSSI             float64 `json:"rssi"`
	TxPowerAt1m      float64 `json:"txPowerAt1m"`
	PathLossExponent float64 `json:"pathLossExponent"`
	RxOffsetDb       float64 `json:"rxOffsetDb"`
	DistanceMetres   float64 `json:"distanceMetres"`
}

type invalidCase struct {
	Name             string   `json:"name"`
	RSSI             *float64 `json:"rssi"`
	TxPowerAt1m      *float64 `json:"txPowerAt1m"`
	PathLossExponent *float64 `json:"pathLossExponent"`
	RxOffsetDb       *float64 `json:"rxOffsetDb"`
}

type intervalCase struct {
	Name             string  `json:"name"`
	RSSI             float64 `json:"rssi"`
	SigmaDb          float64 `json:"sigmaDb"`
	K                float64 `json:"k"`
	TxPowerAt1m      float64 `json:"txPowerAt1m"`
	PathLossExponent float64 `json:"pathLossExponent"`
	RxOffsetDb       float64 `json:"rxOffsetDb"`
	MinMetres        float64 `json:"minMetres"`
	MaxMetres        float64 `json:"maxMetres"`
}

type sigmaCase struct {
	DispersionDb     float64 `json:"dispersionDb"`
	Samples          int     `json:"samples"`
	EffectiveSigmaDb float64 `json:"effectiveSigmaDb"`
}

type calibrationCase struct {
	Name                 string  `json:"name"`
	RSSIAt1m             float64 `json:"rssiAt1m"`
	RSSIAtSecond         float64 `json:"rssiAtSecond"`
	SecondDistanceMetres float64 `json:"secondDistanceMetres"`
	Valid                bool    `json:"valid"`
	PathLossExponent     float64 `json:"pathLossExponent"`
}

type offsetCase struct {
	ReferenceRSSI float64 `json:"referenceRssi"`
	ReceiverRSSI  float64 `json:"receiverRssi"`
	OffsetDb      float64 `json:"offsetDb"`
}

func loadRangeVectors(t *testing.T) rangeVectors {
	t.Helper()
	data, err := os.ReadFile("../../../specs/127-wireless-ble-positioning/contracts/range-vectors.json")
	if err != nil {
		t.Fatalf("read shared range vectors: %v", err)
	}
	var vectors rangeVectors
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatalf("parse shared range vectors: %v", err)
	}
	return vectors
}

func closeEnough(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9*math.Max(1, math.Abs(want))
}

func TestDefaultRangeCalibrationMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	got := DefaultRangeCalibration()
	if got.TxPowerAt1m != vectors.Defaults.TxPowerAt1m ||
		got.PathLossExponent != vectors.Defaults.PathLossExponent ||
		got.RxOffsetDB != vectors.Defaults.RxOffsetDb {
		t.Fatalf("defaults = %+v, want %+v", got, vectors.Defaults)
	}
	if !got.Valid() {
		t.Fatal("default calibration must be valid")
	}
}

func TestRangeLimitsMatchSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	limits := vectors.Limits
	if MinValidRSSI != limits.MinRSSI || MaxValidRSSI != limits.MaxRSSI ||
		MinTxPowerAt1m != limits.MinTxPowerAt1m || MaxTxPowerAt1m != limits.MaxTxPowerAt1m ||
		MinPathLossExponent != limits.MinPathLossExponent || MaxPathLossExponent != limits.MaxPathLossExponent ||
		MinRxOffsetDB != limits.MinRxOffsetDb || MaxRxOffsetDB != limits.MaxRxOffsetDb ||
		RSSIJitterFloorDB != limits.JitterFloorDb || RSSIMaxEffectiveSigmaDB != limits.MaxEffectiveSigmaDb ||
		RangeUncertaintyK != limits.UncertaintyK {
		t.Fatalf("range constants drifted from shared vector limits: %+v", limits)
	}
	if RSSIWindowSampleLimit != limits.WindowSampleLimit ||
		int(RSSIHorizon/time.Second) != limits.StaleHorizonSeconds ||
		RSSIMinValidSamples != limits.MinSamplesForRange {
		t.Fatalf("window limits drifted from shared vectors: sample=%d horizon=%v min=%d",
			RSSIWindowSampleLimit, RSSIHorizon, RSSIMinValidSamples)
	}
}

func TestEstimateDistanceMetresMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	cases := append(append([]distanceCase(nil), vectors.DistanceCases...), vectors.BoundaryCases...)
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			calibration := RangeCalibration{
				TxPowerAt1m:      test.TxPowerAt1m,
				PathLossExponent: test.PathLossExponent,
				RxOffsetDB:       test.RxOffsetDb,
			}
			got, ok := EstimateDistanceMetres(test.RSSI, calibration)
			if !ok {
				t.Fatal("expected a valid distance")
			}
			if !closeEnough(got, test.DistanceMetres) {
				t.Fatalf("distance = %.12f m, want %.12f m", got, test.DistanceMetres)
			}
		})
	}
}

func TestEstimateDistanceMetresRejectsSharedInvalidVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	for _, test := range vectors.InvalidCases {
		t.Run(test.Name, func(t *testing.T) {
			rssi := vectors.Defaults.TxPowerAt1m
			if test.RSSI != nil {
				rssi = *test.RSSI
			}
			txPower := vectors.Defaults.TxPowerAt1m
			if test.TxPowerAt1m != nil {
				txPower = *test.TxPowerAt1m
			}
			pathLoss := vectors.Defaults.PathLossExponent
			if test.PathLossExponent != nil {
				pathLoss = *test.PathLossExponent
			}
			rxOffset := vectors.Defaults.RxOffsetDb
			if test.RxOffsetDb != nil {
				rxOffset = *test.RxOffsetDb
			}
			calibration := RangeCalibration{TxPowerAt1m: txPower, PathLossExponent: pathLoss, RxOffsetDB: rxOffset}
			if distance, ok := EstimateDistanceMetres(rssi, calibration); ok {
				t.Fatalf("invalid case produced distance %v", distance)
			}
		})
	}
}

func TestEstimateIntervalMetresMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	for _, test := range vectors.IntervalCases {
		t.Run(test.Name, func(t *testing.T) {
			calibration := RangeCalibration{
				TxPowerAt1m:      test.TxPowerAt1m,
				PathLossExponent: test.PathLossExponent,
				RxOffsetDB:       test.RxOffsetDb,
			}
			minMetres, maxMetres, ok := EstimateIntervalMetres(test.RSSI, test.SigmaDb, test.K, calibration)
			if !ok {
				t.Fatal("expected a valid interval")
			}
			if !closeEnough(minMetres, test.MinMetres) || !closeEnough(maxMetres, test.MaxMetres) {
				t.Fatalf("interval = [%.12f, %.12f], want [%.12f, %.12f]", minMetres, maxMetres, test.MinMetres, test.MaxMetres)
			}
		})
	}
}

func TestEffectiveRSSISigmaMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	for _, test := range vectors.SigmaCases {
		got := EffectiveRSSISigma(test.DispersionDb, test.Samples)
		if !closeEnough(got, test.EffectiveSigmaDb) {
			t.Fatalf("effective sigma for dispersion=%v samples=%d = %v, want %v",
				test.DispersionDb, test.Samples, got, test.EffectiveSigmaDb)
		}
	}
}

func TestDerivePathLossExponentMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	for _, test := range vectors.CalibrationCases {
		t.Run(test.Name, func(t *testing.T) {
			got, ok := DerivePathLossExponent(test.RSSIAt1m, test.RSSIAtSecond, test.SecondDistanceMetres)
			if ok != test.Valid {
				t.Fatalf("ok = %v, want %v (exponent %v)", ok, test.Valid, got)
			}
			if test.Valid && !closeEnough(got, test.PathLossExponent) {
				t.Fatalf("exponent = %.12f, want %.12f", got, test.PathLossExponent)
			}
		})
	}
}

func TestDeriveReceiverOffsetDBMatchesSharedVectors(t *testing.T) {
	vectors := loadRangeVectors(t)
	for _, test := range vectors.OffsetCases {
		got, ok := DeriveReceiverOffsetDB(test.ReferenceRSSI, test.ReceiverRSSI)
		if !ok {
			t.Fatal("expected valid offset")
		}
		if !closeEnough(got, test.OffsetDb) {
			t.Fatalf("offset = %v, want %v", got, test.OffsetDb)
		}
	}
}

func TestRangeHelpersRejectNonFiniteValues(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	if ValidRSSI(nan) || ValidRSSI(inf) {
		t.Fatal("non-finite RSSI must be invalid")
	}
	if (RangeCalibration{TxPowerAt1m: nan, PathLossExponent: 2.5}).Valid() {
		t.Fatal("NaN tx power must be invalid")
	}
	if (RangeCalibration{TxPowerAt1m: -59, PathLossExponent: inf}).Valid() {
		t.Fatal("infinite path loss must be invalid")
	}
	if _, _, ok := EstimateIntervalMetres(-69, nan, 1.5, DefaultRangeCalibration()); ok {
		t.Fatal("NaN sigma must be invalid")
	}
	if _, ok := DerivePathLossExponent(-59, -79, nan); ok {
		t.Fatal("NaN distance must be invalid")
	}
	if _, ok := DeriveReceiverOffsetDB(-65, nan); ok {
		t.Fatal("NaN receiver RSSI must be invalid")
	}
}
