package intent_test

import (
	"node-herder/internal/mcp/intent"
	"testing"
	"time"
)

func TestParseRange_OffsetAndHubZone(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		from     string
		to       string
		loc      *time.Location
		wantFrom time.Time
		wantTo   time.Time
	}{
		{
			name:     "RFC3339 offsets are exact",
			from:     "2026-07-01T09:00:00+02:00",
			to:       "2026-07-01T11:00:00+02:00",
			loc:      time.UTC,
			wantFrom: time.Date(2026, 7, 1, 7, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC),
		},
		{
			name:     "offset-less values use the hub zone",
			from:     "2026-07-01T09:00:00",
			to:       "2026-07-01T11:00:00",
			loc:      london,
			wantFrom: time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC), // BST +01:00
			wantTo:   time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC),
		},
		{
			name:     "date-only to covers the whole hub day",
			from:     "2026-01-01",
			to:       "2026-01-02",
			loc:      london,
			wantFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 1, 2, 23, 59, 59, 999999999, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to, err := intent.ParseRange(tt.from, tt.to, tt.loc)
			if err != nil {
				t.Fatal(err)
			}
			if !from.Equal(tt.wantFrom) {
				t.Fatalf("from = %s, want %s", from, tt.wantFrom)
			}
			if !to.Equal(tt.wantTo) {
				t.Fatalf("to = %s, want %s", to, tt.wantTo)
			}
		})
	}
}

func TestParseRange_RejectsInvalidRanges(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		from string
		to   string
	}{
		{name: "missing to", from: "2026-01-01T10:00:00", to: ""},
		{name: "missing from", from: "", to: "2026-01-01T10:00:00"},
		{name: "unparsable", from: "yesterday", to: "today"},
		{name: "not ordered", from: "2026-01-02T10:00:00", to: "2026-01-01T10:00:00"},
		{name: "equal", from: "2026-01-01T10:00:00", to: "2026-01-01T10:00:00"},
		{name: "too long", from: "2025-01-01T00:00:00", to: "2026-01-03T00:00:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := intent.ParseRange(tt.from, tt.to, london); err == nil {
				t.Fatal("invalid range was accepted")
			}
		})
	}
}

func TestTranslate_ExplicitRangeOverridesTimeScope(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	i := &intent.Intent{
		TargetName: "attic sensor",
		Metrics:    []string{"temperature"},
		TimeScope:  "today",
		From:       "2026-02-01T00:00:00",
		To:         "2026-02-02T00:00:00",
	}
	req, err := intent.Translate(i, "dev1", intent.TranslateOptions{Timezone: london, Clock: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	wantFrom := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	wantTo := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	if !req.Time.From.Equal(wantFrom) || !req.Time.To.Equal(wantTo) {
		t.Fatalf("range = %s..%s, want %s..%s", req.Time.From, req.Time.To, wantFrom, wantTo)
	}
}

func TestTranslate_InvalidExplicitRangeReturnsError(t *testing.T) {
	i := &intent.Intent{
		TargetName: "attic sensor",
		Metrics:    []string{"temperature"},
		From:       "2026-02-02T00:00:00",
		To:         "2026-02-01T00:00:00",
	}
	if _, err := intent.Translate(i, "dev1", intent.DefaultTranslateOptions); err == nil {
		t.Fatal("invalid explicit range translated without an error")
	}
}
