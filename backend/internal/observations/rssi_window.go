package observations

import (
	"math"
	"sort"
	"time"

	model "node-herder/models/observations"
)

// RSSI window limits. The window shares the service's existing sample/horizon constants
// so the legacy snapshot trend and the new range window cannot drift apart; memory stays
// bounded and a quiet device does not report a fresh range.
const (
	// RSSIWindowSampleLimit is the maximum stored readings per source/identity window.
	RSSIWindowSampleLimit = rssiWindowSize
	// RSSIHorizon is how old a reading may be while still contributing to a range estimate.
	RSSIHorizon = rssiTrendHorizon
	// RSSIMinValidSamples is the minimum fresh readings required before range is considered valid.
	RSSIMinValidSamples = rssiTrendMinReadings
)

// RSSISample is one timestamped reading in a window. At is hub receipt time, not a
// hardware on-air timestamp.
type RSSISample struct {
	RSSI int
	At   time.Time
}

// RSSISummary is the deterministic output of summarizing a window at a time.
// Samples counts fresh non-future readings at the requested time (never future/dead
// samples); Valid is true only with enough fresh samples. Smoothed is the median in dBm,
// DispersionDB is MAD-based sigma in dB, LastSeen is the newest stored non-future sample
// timestamp (kept even when stale), and Fresh reports whether the window is current.
type RSSISummary struct {
	Valid        bool
	Samples      int
	Smoothed     float64
	DispersionDB float64
	LastSeen     time.Time
	Fresh        bool
	Trend        string
	TrendDeltaDB float64
}

// RSSIWindow stores a bounded, time-ordered window of valid RSSI readings.
// Observe drops invalid readings and keeps the newest samples sorted by timestamp.
// A zero-value window is ready to use; it is not safe for concurrent mutation.
type RSSIWindow struct {
	samples []RSSISample
}

// Observe adds one reading if it is valid, timestamped and retainable, preserving
// timestamp order and dropping the oldest sample above RSSIWindowSampleLimit. It returns
// whether the reading is retained in the bounded window; repeated timestamps keep
// insertion order. Freshness is evaluated by Summary at the caller's clock time.
func (w *RSSIWindow) Observe(rssi int, at time.Time) bool {
	if !ValidRSSI(float64(rssi)) || at.IsZero() {
		return false
	}
	if len(w.samples) >= RSSIWindowSampleLimit && at.Before(w.samples[0].At) {
		return false
	}
	index := sort.Search(len(w.samples), func(i int) bool {
		return w.samples[i].At.After(at)
	})
	w.samples = append(w.samples, RSSISample{})
	copy(w.samples[index+1:], w.samples[index:])
	w.samples[index] = RSSISample{RSSI: rssi, At: at}
	if len(w.samples) > RSSIWindowSampleLimit {
		drop := len(w.samples) - RSSIWindowSampleLimit
		w.samples = append([]RSSISample(nil), w.samples[drop:]...)
		return index >= drop
	}
	return true
}

// Summary computes the median, MAD-based dispersion and trend over fresh non-future
// readings at now. A summary is valid only with at least RSSIMinValidSamples fresh
// readings; stale, future-only or insufficient input returns Valid=false and an unknown
// trend without inventing data, while LastSeen still reports the newest stored non-future
// timestamp for diagnostics.
func (w *RSSIWindow) Summary(now time.Time) RSSISummary {
	summary := RSSISummary{Trend: model.TrendUnknown}
	fresh := make([]RSSISample, 0, len(w.samples))
	for _, sample := range w.samples {
		if sample.At.After(now) {
			continue
		}
		summary.LastSeen = sample.At
		if now.Sub(sample.At) > RSSIHorizon {
			continue
		}
		fresh = append(fresh, sample)
	}
	summary.Samples = len(fresh)
	if len(fresh) == 0 {
		return summary
	}
	summary.Fresh = true

	values := make([]float64, len(fresh))
	readings := make([]rssiReading, len(fresh))
	for index, sample := range fresh {
		values[index] = float64(sample.RSSI)
		readings[index] = rssiReading{RSSI: sample.RSSI, At: sample.At}
	}
	summary.Smoothed = medianFloat(values)
	summary.DispersionDB = medianAbsoluteDeviation(values, summary.Smoothed)
	trend := computeTrend(readings, now)
	summary.Trend = trend.Trend
	summary.TrendDeltaDB = trend.DeltaDB
	summary.Valid = len(fresh) >= RSSIMinValidSamples
	return summary
}

// medianFloat returns the median of values without mutating the caller's slice.
// An empty slice yields zero; the caller checks length.
func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	ordered := append([]float64(nil), values...)
	sort.Float64s(ordered)
	middle := len(ordered) / 2
	if len(ordered)%2 == 1 {
		return ordered[middle]
	}
	return (ordered[middle-1] + ordered[middle]) / 2
}

// medianAbsoluteDeviation returns 1.4826 times the median absolute deviation from center,
// a robust estimate of sigma in the same units as values. Empty input yields zero.
func medianAbsoluteDeviation(values []float64, center float64) float64 {
	if len(values) == 0 {
		return 0
	}
	deviations := make([]float64, len(values))
	for index, value := range values {
		deviations[index] = math.Abs(value - center)
	}
	return 1.4826 * medianFloat(deviations)
}
