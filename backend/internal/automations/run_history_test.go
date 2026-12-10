package automations_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"node-herder/internal/automations"
	"node-herder/mocks"
)

func TestRunHistoryBoundsAndClear(t *testing.T) {
	history := automations.NewRunHistory(automations.WithRunHistoryLimits(2, 5))
	for i := 0; i < 3; i++ {
		history.Record(automations.AutomationRun{
			AutomationID: "a",
			TriggerName:  "action",
			Origin:       automations.AutomationOriginDevice,
			Outcome:      automations.AutomationOutcomeSuccess,
		})
	}
	for i := 0; i < 2; i++ {
		history.Record(automations.AutomationRun{
			AutomationID: "b",
			TriggerName:  "action",
			Origin:       automations.AutomationOriginManual,
			Outcome:      automations.AutomationOutcomeSuccess,
		})
	}

	if got := len(history.List("a")); got != 2 {
		t.Fatalf("per-automation cap = %d, want 2", got)
	}
	if got := len(history.List("b")); got != 2 {
		t.Fatalf("b records = %d, want 2", got)
	}
	history.Record(automations.AutomationRun{AutomationID: "c", TriggerName: "action", Origin: automations.AutomationOriginSun, Outcome: automations.AutomationOutcomeSuccess})
	history.Record(automations.AutomationRun{AutomationID: "c", TriggerName: "action", Origin: automations.AutomationOriginSun, Outcome: automations.AutomationOutcomeSuccess})
	if got := len(history.List("a")); got != 1 {
		t.Fatalf("global cap left %d a records, want 1", got)
	}
	if got := len(history.List("b")); got != 2 {
		t.Fatalf("global cap changed b: %d", got)
	}
	if got := len(history.List("c")); got != 2 {
		t.Fatalf("global cap changed c: %d", got)
	}
	history.Clear("a")
	if got := history.List("a"); len(got) != 0 {
		t.Fatalf("clear left %d records", len(got))
	}
	if got := len(history.List("b")); got != 2 {
		t.Fatalf("clear affected another automation: %d", got)
	}
	history.ClearAll()
	if got := len(history.List("b")); got != 0 {
		t.Fatalf("ClearAll left %d records", got)
	}
}

func TestRunHistorySanitizesAndCapsErrors(t *testing.T) {
	history := automations.NewRunHistory()
	history.Record(automations.AutomationRun{
		AutomationID: "a",
		TriggerName:  "action",
		Origin:       automations.AutomationOriginDevice,
		Outcome:      automations.AutomationOutcomeFailure,
		Error:        "line one\nline two\t" + strings.Repeat("x", 600),
	})
	records := history.List("a")
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	got := records[0].Error
	if strings.ContainsAny(got, "\n\r\t") {
		t.Fatalf("control characters survived: %q", got)
	}
	if len([]rune(got)) > 500 {
		t.Fatalf("error length = %d, want <= 500", len([]rune(got)))
	}
	if !strings.HasPrefix(got, "line one line two ") {
		t.Fatalf("sanitized text = %q", got)
	}
}

func TestRunHistoryObserverAndClock(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	var observed []automations.AutomationRun
	history := automations.NewRunHistory(
		automations.WithRunHistoryClock(clock),
		automations.WithRunHistoryObserver(func(run automations.AutomationRun) {
			observed = append(observed, run)
		}),
	)
	history.Record(automations.AutomationRun{
		AutomationID: "a",
		TriggerName:  "sunset",
		Origin:       automations.AutomationOriginSun,
		Outcome:      automations.AutomationOutcomeSuccess,
	})
	if len(observed) != 1 {
		t.Fatalf("observer calls = %d, want 1", len(observed))
	}
	if observed[0].ID == 0 || !observed[0].At.Equal(now) {
		t.Fatalf("observer record missing id/time: %+v", observed[0])
	}
	records := history.List("a")
	if len(records) != 1 || records[0] != observed[0] {
		t.Fatalf("stored record differs from observer: %+v vs %+v", records, observed)
	}
}

func TestRunHistoryIgnoresInvalidRecords(t *testing.T) {
	history := automations.NewRunHistory()
	history.Record(automations.AutomationRun{TriggerName: "action"})
	if got := history.List(""); len(got) != 0 {
		t.Fatalf("empty automation id stored %d records", len(got))
	}
}

func TestRunHistoryEvictionKeepsNewest(t *testing.T) {
	history := automations.NewRunHistory(automations.WithRunHistoryLimits(2, 5))
	record := func(id string) {
		history.Record(automations.AutomationRun{
			AutomationID: id, TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
		})
	}
	for i := 0; i < 3; i++ {
		record("a")
	}
	for i := 0; i < 2; i++ {
		record("b")
	}
	for i := 0; i < 2; i++ {
		record("c")
	}
	ids := func(id string) []uint64 {
		records := history.List(id)
		out := make([]uint64, len(records))
		for i, record := range records {
			out[i] = record.ID
		}
		return out
	}
	if got := ids("a"); len(got) != 1 || got[0] != 3 {
		t.Fatalf("a ids = %v, want [3]", got)
	}
	if got := ids("b"); len(got) != 2 || got[0] != 4 || got[1] != 5 {
		t.Fatalf("b ids = %v, want [4 5]", got)
	}
	if got := ids("c"); len(got) != 2 || got[0] != 6 || got[1] != 7 {
		t.Fatalf("c ids = %v, want [6 7]", got)
	}
}

func TestRunHistoryGenerationAdvancesOnClear(t *testing.T) {
	history := automations.NewRunHistory()
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	if got := history.Generation("a"); got != 0 {
		t.Fatalf("initial generation = %d", got)
	}
	records, generation := history.Snapshot("a")
	if len(records) != 1 || generation != 0 {
		t.Fatalf("snapshot = %+v gen %d", records, generation)
	}
	cleared, generation := history.ClearSnapshot("a")
	if len(cleared) != 0 || generation != 1 {
		t.Fatalf("clear snapshot = %+v gen %d", cleared, generation)
	}
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	records = history.List("a")
	if len(records) != 1 || records[0].Generation != 1 {
		t.Fatalf("post-clear record = %+v", records)
	}
}

func TestRunHistoryRecordsFailureOutcome(t *testing.T) {
	history := automations.NewRunHistory()
	history.Record(automations.AutomationRun{
		AutomationID: "a",
		TriggerName:  "action",
		Origin:       automations.AutomationOriginManual,
		Outcome:      automations.AutomationOutcomeFailure,
		Error:        errors.New("publish failed").Error(),
	})
	records := history.List("a")
	if len(records) != 1 || records[0].Outcome != automations.AutomationOutcomeFailure {
		t.Fatalf("failure record = %+v", records)
	}
}
