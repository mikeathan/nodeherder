package observations

import (
	"math"
	"testing"
	"time"

	model "node-herder/models/observations"
)

func TestRSSIWindowRejectsInvalidReadings(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	for _, rssi := range []int{0, -127, -121, 20} {
		if window.Observe(rssi, base) {
			t.Fatalf("invalid RSSI %d was accepted", rssi)
		}
	}
	if window.Observe(-60, time.Time{}) {
		t.Fatal("zero timestamp was accepted")
	}
	summary := window.Summary(base)
	if summary.Samples != 0 || summary.Valid || summary.Trend != model.TrendUnknown {
		t.Fatalf("summary = %+v, want empty invalid unknown", summary)
	}
}

func TestRSSIWindowSummaryIsOrderIndependent(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	times := []time.Time{base, base.Add(time.Second), base.Add(2 * time.Second)}
	values := []int{-59, -61, -60}
	order := []int{2, 0, 1}
	ordered := RSSIWindow{}
	for i, value := range values {
		ordered.Observe(value, times[i])
	}
	shuffled := RSSIWindow{}
	for _, index := range order {
		shuffled.Observe(values[index], times[index])
	}
	at := base.Add(3 * time.Second)
	first := ordered.Summary(at)
	second := shuffled.Summary(at)
	if !first.Valid || first.Samples != 3 {
		t.Fatalf("summary = %+v, want valid with 3 samples", first)
	}
	if first.Smoothed != -60 || second.Smoothed != -60 {
		t.Fatalf("smoothed = %v/%v, want -60", first.Smoothed, second.Smoothed)
	}
	wantDispersion := 1.4826
	if math.Abs(first.DispersionDB-wantDispersion) > 1e-9 || math.Abs(second.DispersionDB-wantDispersion) > 1e-9 {
		t.Fatalf("dispersion = %v/%v, want %v", first.DispersionDB, second.DispersionDB, wantDispersion)
	}
	if first.Trend != second.Trend || first.TrendDeltaDB != second.TrendDeltaDB {
		t.Fatalf("trend differs by insertion order: %+v vs %+v", first, second)
	}
	if first.LastSeen != times[2] || !first.Fresh {
		t.Fatalf("last seen/fresh = %v/%v, want %v/true", first.LastSeen, first.Fresh, times[2])
	}
}

func TestRSSIWindowRequiresMinimumFreshSamples(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	window.Observe(-60, base)
	window.Observe(-61, base.Add(time.Second))
	summary := window.Summary(base.Add(2 * time.Second))
	if summary.Valid || summary.Samples != 2 {
		t.Fatalf("two samples summary = %+v, want invalid with 2 samples", summary)
	}
	window.Observe(-62, base.Add(2*time.Second))
	if summary := window.Summary(base.Add(3 * time.Second)); !summary.Valid || summary.Samples != 3 {
		t.Fatalf("three samples summary = %+v, want valid", summary)
	}
}

func TestRSSIWindowStalesOutOldReadings(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	for i := 0; i < 3; i++ {
		window.Observe(-60-i, base.Add(time.Duration(i)*time.Second))
	}
	summary := window.Summary(base.Add(RSSIHorizon + 3*time.Second))
	if summary.Valid || summary.Fresh || summary.Samples != 0 || summary.Trend != model.TrendUnknown {
		t.Fatalf("stale summary = %+v, want invalid stale unknown with no samples", summary)
	}
	if summary.LastSeen != base.Add(2*time.Second) {
		t.Fatalf("stale LastSeen = %v, want newest stored timestamp %v", summary.LastSeen, base.Add(2*time.Second))
	}
}

func TestRSSIWindowIgnoresFutureReadings(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	window.Observe(-60, base)
	window.Observe(-61, base.Add(time.Second))
	window.Observe(-62, base.Add(2*time.Second))
	window.Observe(-40, base.Add(time.Minute))
	summary := window.Summary(base.Add(3 * time.Second))
	if !summary.Valid || summary.Samples != 3 {
		t.Fatalf("future reading changed fresh samples: %+v", summary)
	}
	if summary.Smoothed != -61 || summary.LastSeen != base.Add(2*time.Second) {
		t.Fatalf("future reading changed summary: %+v", summary)
	}
	if got := window.Summary(base.Add(-time.Second)); got.Valid || got.Fresh || got.Samples != 0 || !got.LastSeen.IsZero() {
		t.Fatalf("all-future view = %+v, want invalid with zero last seen", got)
	}
}

func TestRSSIWindowBoundsStoredSamplesAndEvictionResult(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	for i := 0; i < RSSIWindowSampleLimit; i++ {
		if !window.Observe(-60-i%5, base.Add(time.Duration(i)*time.Millisecond)) {
			t.Fatalf("sample %d was unexpectedly rejected", i)
		}
	}
	if window.Observe(-70, base.Add(-time.Millisecond)) {
		t.Fatal("older sample trimmed by the bounded window reported retained")
	}
	if !window.Observe(-61, base.Add(time.Second)) {
		t.Fatal("newest sample was not retained")
	}
	for i := 0; i < 20; i++ {
		window.Observe(-60-i%5, base.Add(time.Duration(i+2)*time.Millisecond))
	}
	if len(window.samples) != RSSIWindowSampleLimit {
		t.Fatalf("stored samples = %d, want bounded %d", len(window.samples), RSSIWindowSampleLimit)
	}
	summary := window.Summary(base.Add(2 * time.Second))
	if summary.Samples != RSSIWindowSampleLimit {
		t.Fatalf("summary samples = %d, want %d", summary.Samples, RSSIWindowSampleLimit)
	}
}

func TestRSSIWindowEvenCountMedianAveragesMiddle(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	window := RSSIWindow{}
	for i, value := range []int{-62, -61, -60, -59} {
		window.Observe(value, base.Add(time.Duration(i)*time.Second))
	}
	summary := window.Summary(base.Add(5 * time.Second))
	if summary.Smoothed != -60.5 {
		t.Fatalf("even-count median = %v, want -60.5", summary.Smoothed)
	}
	if math.Abs(summary.DispersionDB-1.4826) > 1e-9 {
		t.Fatalf("dispersion = %v, want 1.4826", summary.DispersionDB)
	}
}

func TestRSSIWindowTrendDirection(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	approaching := RSSIWindow{}
	receding := RSSIWindow{}
	for i, value := range []int{-78, -77, -77, -63, -62, -62} {
		at := base.Add(time.Duration(i) * time.Second)
		approaching.Observe(value, at)
	}
	for i, value := range []int{-62, -62, -63, -77, -77, -78} {
		at := base.Add(time.Duration(i) * time.Second)
		receding.Observe(value, at)
	}
	now := base.Add(7 * time.Second)
	if got := approaching.Summary(now); got.Trend != model.TrendApproaching || got.TrendDeltaDB <= 0 {
		t.Fatalf("approaching summary = %+v", got)
	}
	if got := receding.Summary(now); got.Trend != model.TrendReceding || got.TrendDeltaDB >= 0 {
		t.Fatalf("receding summary = %+v", got)
	}
}
