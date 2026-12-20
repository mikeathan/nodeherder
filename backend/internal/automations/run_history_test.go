package automations_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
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
	if err := history.Clear("a"); err != nil {
		t.Fatalf("clear: %v", err)
	}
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
	cleared, generation, clearedThrough, err := history.ClearSnapshot("a")
	if err != nil || len(cleared) != 0 || generation != 1 || clearedThrough < 1 {
		t.Fatalf("clear snapshot = %+v gen %d through %d err %v", cleared, generation, clearedThrough, err)
	}
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	records = history.List("a")
	if len(records) != 1 || records[0].Generation != 1 {
		t.Fatalf("post-clear record = %+v", records)
	}
}

func TestRunHistorySummaryAndClearAllSnapshot(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return base })
	history := automations.NewRunHistory(automations.WithRunHistoryClock(clock))
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	clock.Advance(time.Minute)
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeFailure,
	})
	history.Record(automations.AutomationRun{
		AutomationID: "b", TriggerName: "sunset", Origin: automations.AutomationOriginSun, Outcome: automations.AutomationOutcomeSuccess,
	})

	summary := history.Summary("a")
	if summary.Total != 2 || summary.Failures != 1 || summary.LastOutcome != automations.AutomationOutcomeFailure {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.LastAt == nil || !summary.LastAt.Equal(base.Add(time.Minute)) {
		t.Fatalf("summary lastAt = %v", summary.LastAt)
	}
	if len(summary.Recent) != 2 || summary.Recent[0].Outcome != automations.AutomationOutcomeSuccess ||
		summary.Recent[1].Outcome != automations.AutomationOutcomeFailure || summary.Recent[1].At.IsZero() {
		t.Fatalf("summary recent = %+v", summary.Recent)
	}
	if empty := history.Summary("missing"); empty.Total != 0 || empty.Failures != 0 || empty.LastAt != nil || len(empty.Recent) != 0 {
		t.Fatalf("missing summary = %+v", empty)
	}

	cleared, err := history.ClearAllSnapshot()
	if err != nil {
		t.Fatalf("ClearAllSnapshot: %v", err)
	}
	if cleared.Runs != 3 || cleared.Automations != 2 {
		t.Fatalf("clear result = %+v", cleared)
	}
	if cleared.Generations["a"] != 1 || cleared.Generations["b"] != 1 {
		t.Fatalf("clear generations = %+v", cleared.Generations)
	}
	if len(history.List("a")) != 0 || len(history.List("b")) != 0 {
		t.Fatal("ClearAllSnapshot left records")
	}
	if summary := history.Summary("a"); summary.Total != 0 {
		t.Fatalf("summary after clear = %+v", summary)
	}
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	if got := history.List("a"); len(got) != 1 || got[0].Generation != 1 {
		t.Fatalf("post-clear record = %+v, want generation 1", got)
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

func TestPersistentRunHistorySurvivesRestartWithGenerationsAndIds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store, err := automations.OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := automations.NewPersistentRunHistory(store)
	if err != nil {
		t.Fatal(err)
	}
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", At: base,
		Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	history.Record(automations.AutomationRun{
		AutomationID: "b", TriggerName: "sunset", At: base.Add(time.Second),
		Origin: automations.AutomationOriginSun, Outcome: automations.AutomationOutcomeFailure,
		Error: "line one\nline two",
	})
	_, generation, _, err := history.ClearSnapshot("a")
	if err != nil || generation != 1 {
		t.Fatalf("clear generation = %d err %v, want 1", generation, err)
	}
	history.Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", At: base.Add(2 * time.Second),
		Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeSuccess,
	})
	history.Record(automations.AutomationRun{
		AutomationID: "c", TriggerName: "inst-air/category", At: base.Add(1500 * time.Millisecond),
		Origin: automations.AutomationOriginIntegration, Outcome: automations.AutomationOutcomeSuccess,
	})
	beforeA := history.List("a")
	if len(beforeA) != 1 || beforeA[0].Generation != 1 {
		t.Fatalf("a records after clear = %+v", beforeA)
	}
	beforeB := history.List("b")
	if len(beforeB) != 1 || beforeB[0].Error != "line one line two" {
		t.Fatalf("b records = %+v", beforeB)
	}
	beforeC := history.List("c")
	if len(beforeC) != 1 || beforeC[0].Origin != automations.AutomationOriginIntegration {
		t.Fatalf("c records = %+v", beforeC)
	}
	maxID := beforeA[0].ID
	if beforeB[0].ID > maxID {
		maxID = beforeB[0].ID
	}
	if beforeC[0].ID > maxID {
		maxID = beforeC[0].ID
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore, err := automations.OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := automations.NewPersistentRunHistory(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	gotA := reopened.List("a")
	gotB := reopened.List("b")
	gotC := reopened.List("c")
	if len(gotA) != 1 || gotA[0].ID != beforeA[0].ID || gotA[0].Generation != 1 {
		t.Fatalf("restored a = %+v, want %+v", gotA, beforeA)
	}
	if len(gotB) != 1 || gotB[0].ID != beforeB[0].ID || gotB[0].Error != "line one line two" {
		t.Fatalf("restored b = %+v, want %+v", gotB, beforeB)
	}
	if len(gotC) != 1 || gotC[0].Origin != automations.AutomationOriginIntegration || gotC[0].TriggerName != "inst-air/category" {
		t.Fatalf("restored c = %+v, want %+v", gotC, beforeC)
	}
	reopened.Record(automations.AutomationRun{
		AutomationID: "d", TriggerName: "action", At: base.Add(3 * time.Second),
		Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
	})
	if got := reopened.List("d"); len(got) != 1 || got[0].ID <= maxID {
		t.Fatalf("new id after restart = %+v, want > %d", got, maxID)
	}
	// Removing an automation deletes its persisted entry; clearing another persists its generation.
	reopened.Remove("b")
	if err := reopened.Clear("a"); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	finalStore, err := automations.OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	final, err := automations.NewPersistentRunHistory(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	if got := final.List("b"); len(got) != 0 {
		t.Fatalf("removed b restored: %+v", got)
	}
	if got := final.List("a"); len(got) != 0 {
		t.Fatalf("cleared a restored: %+v", got)
	}
	if got := final.Generation("a"); got != 2 {
		t.Fatalf("a generation = %d, want 2", got)
	}
	if err := final.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunHistoryObserverRunsOutsideOperationLock(t *testing.T) {
	var history *automations.RunHistory
	observed := make(chan struct{})
	history = automations.NewRunHistory(automations.WithRunHistoryObserver(func(run automations.AutomationRun) {
		// Clear acquires opMu; if Record still held it while invoking the
		// observer this would deadlock.
		if err := history.Clear("other"); err != nil {
			t.Errorf("observer clear: %v", err)
		}
		close(observed)
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		history.Record(automations.AutomationRun{AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess})
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Record blocked observer while holding operation lock")
	}
	select {
	case <-observed:
	case <-time.After(2 * time.Second):
		t.Fatal("observer did not run")
	}
}

func TestRunHistoryObserverCallbacksStayInRunIDOrder(t *testing.T) {
	var mu sync.Mutex
	var observed []uint64
	history := automations.NewRunHistory(automations.WithRunHistoryObserver(func(run automations.AutomationRun) {
		if run.ID == 1 {
			time.Sleep(30 * time.Millisecond)
		}
		mu.Lock()
		observed = append(observed, run.ID)
		mu.Unlock()
	}))
	start := make(chan struct{})
	var wg sync.WaitGroup
	const count = 20
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			history.Record(automations.AutomationRun{
				AutomationID: "a", TriggerName: "action",
				Origin: automations.AutomationOriginDevice, Outcome: automations.AutomationOutcomeSuccess,
			})
		}()
	}
	close(start)
	wg.Wait()
	if len(observed) != count {
		t.Fatalf("observed %d callbacks, want %d", len(observed), count)
	}
	for index, id := range observed {
		if id != uint64(index+1) {
			t.Fatalf("observer order = %v, want ascending run ids", observed)
		}
	}
}

func TestRunHistoryClearWatermarkSerializesZero(t *testing.T) {
	history := automations.NewRunHistory()
	_, _, through, err := history.ClearSnapshot("a")
	if err != nil || through != 0 {
		t.Fatalf("empty clear through = %d err = %v", through, err)
	}
	snapshot, err := json.Marshal(automations.AutomationHistory{AutomationID: "a", Records: []automations.AutomationRun{}, Cleared: true, ClearedThrough: through})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(snapshot), `"clearedThrough":0`) {
		t.Fatalf("clear snapshot omitted zero watermark: %s", snapshot)
	}
	result, err := json.Marshal(automations.AutomationHistoryClearResult{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result), `"clearedThrough":0`) {
		t.Fatalf("clear result omitted zero watermark: %s", result)
	}
}
