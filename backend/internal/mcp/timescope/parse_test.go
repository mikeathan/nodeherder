package timescope_test

import (
	"node-herder/internal/mcp/timescope"
	"testing"
	"time"
)

func TestTimeScope_Parse(t *testing.T) {
	// Fixed time for testing: 2024-01-15 14:30:00 UTC
	fixedTime := time.Date(2024, 1, 15, 14, 30, 0, 0, time.UTC)
	clock := func() time.Time { return fixedTime }

	ts := timescope.New(
		timescope.WithTimezone(time.UTC),
		timescope.WithClock(clock),
	)

	tests := []struct {
		name     string
		scope    string
		wantFrom time.Time
		wantTo   time.Time
	}{
		{
			name:     "today",
			scope:    "today",
			wantFrom: time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC),
			wantTo:   fixedTime,
		},
		{
			name:     "yesterday",
			scope:    "yesterday",
			wantFrom: time.Date(2024, 1, 14, 0, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "last_24_hours",
			scope:    "last_24_hours",
			wantFrom: fixedTime.Add(-24 * time.Hour),
			wantTo:   fixedTime,
		},
		{
			name:     "last_7_days",
			scope:    "last_7_days",
			wantFrom: fixedTime.Add(-7 * 24 * time.Hour),
			wantTo:   fixedTime,
		},
		{
			name:     "last_hour",
			scope:    "last_hour",
			wantFrom: fixedTime.Add(-1 * time.Hour),
			wantTo:   fixedTime,
		},
		{
			name:     "unknown scope defaults to last_24_hours",
			scope:    "unknown",
			wantFrom: fixedTime.Add(-24 * time.Hour),
			wantTo:   fixedTime,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ts.Parse(tt.scope)
			if !result.From.Equal(tt.wantFrom) {
				t.Errorf("Parse(%q).From = %v, want %v", tt.scope, result.From, tt.wantFrom)
			}
			if !result.To.Equal(tt.wantTo) {
				t.Errorf("Parse(%q).To = %v, want %v", tt.scope, result.To, tt.wantTo)
			}
		})
	}
}

func TestTimeScope_ParseCaseInsensitive(t *testing.T) {
	fixedTime := time.Date(2024, 1, 15, 14, 30, 0, 0, time.UTC)
	ts := timescope.New(
		timescope.WithClock(func() time.Time { return fixedTime }),
	)

	scopes := []string{"TODAY", "Today", "today", "ToDay"}
	for _, scope := range scopes {
		result := ts.Parse(scope)
		if result == nil {
			t.Errorf("Parse(%q) returned nil", scope)
		}
	}
}

func TestTimeScope_CalendarScopesUseHubTimezone(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-07-01 00:30 UTC is 01:30 BST in London.
	fixed := time.Date(2026, 7, 1, 0, 30, 0, 0, time.UTC)
	ts := timescope.New(
		timescope.WithTimezone(london),
		timescope.WithClock(func() time.Time { return fixed }),
	)
	today := ts.Parse("today")
	if want := time.Date(2026, 6, 30, 23, 0, 0, 0, time.UTC); !today.From.Equal(want) {
		t.Fatalf("today.From = %s, want %s", today.From, want)
	}
	yesterday := ts.Parse("yesterday")
	if want := time.Date(2026, 6, 29, 23, 0, 0, 0, time.UTC); !yesterday.From.Equal(want) {
		t.Fatalf("yesterday.From = %s, want %s", yesterday.From, want)
	}
	if want := time.Date(2026, 6, 30, 23, 0, 0, 0, time.UTC); !yesterday.To.Equal(want) {
		t.Fatalf("yesterday.To = %s, want %s", yesterday.To, want)
	}
}
