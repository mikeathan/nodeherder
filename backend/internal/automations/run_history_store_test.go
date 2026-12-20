package automations

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"node-herder/utils/storage"
)

type failingSetKV struct {
	storage.KeyValueDatabase
	fail       atomic.Bool
	batchCalls atomic.Int32
}

func (f *failingSetKV) Set(key, value []byte) error {
	if f.fail.Load() {
		return errors.New("injected set failure")
	}
	return f.KeyValueDatabase.Set(key, value)
}

func (f *failingSetKV) ApplyBatch(entries []storage.KeyValueEntry, deletes [][]byte) error {
	f.batchCalls.Add(1)
	if f.fail.Load() {
		return errors.New("injected batch failure")
	}
	return f.KeyValueDatabase.ApplyBatch(entries, deletes)
}

func TestRunHistoryStoreLoadSkipsCorruptEntriesAndRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	kv, err := storage.NewBoltKeyValueDatabase(path, runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	valid := storedAutomationHistory{
		Records:    []AutomationRun{{ID: 3, AutomationID: "a", TriggerName: "action", At: time.Now().UTC(), Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess}},
		Generation: 2,
	}
	encoded, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.Set([]byte("a"), encoded); err != nil {
		t.Fatal(err)
	}
	if err := kv.Set([]byte("corrupt"), []byte("{broken")); err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(storedRunHistoryMeta{NextID: 9})
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.Set([]byte(runHistoryMetaKey), meta); err != nil {
		t.Fatal(err)
	}
	if err := kv.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	entries, nextID, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if nextID != 9 {
		t.Fatalf("nextID = %d, want 9", nextID)
	}
	if len(entries) != 1 || entries["a"].Generation != 2 || len(entries["a"].Records) != 1 {
		t.Fatalf("loaded entries = %+v", entries)
	}
	if _, ok := entries["corrupt"]; ok {
		t.Fatal("corrupt entry was accepted")
	}

	if err := store.write(map[string]storedAutomationHistory{
		"b": {Records: []AutomationRun{{ID: 10, AutomationID: "b", TriggerName: "action", At: time.Now().UTC(), Origin: AutomationOriginManual, Outcome: AutomationOutcomeFailure}}, Generation: 1},
	}, []string{"a"}, 11); err != nil {
		t.Fatal(err)
	}
	entries, nextID, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if nextID != 11 || len(entries) != 1 || entries["b"].Records[0].ID != 10 {
		t.Fatalf("after write entries=%+v nextID=%d", entries, nextID)
	}
	if _, ok := entries["a"]; ok {
		t.Fatal("deleted entry still present")
	}
	if err := store.reset(12); err != nil {
		t.Fatal(err)
	}
	entries, nextID, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || nextID != 12 {
		t.Fatalf("after reset entries=%+v nextID=%d", entries, nextID)
	}
}

func TestPersistentRunHistoryClearAndRemoveAreDurableWithoutClose(t *testing.T) {
	store, err := OpenRunHistoryStoreAt(filepath.Join(t.TempDir(), "automation-history.db"))
	if err != nil {
		t.Fatal(err)
	}
	history, err := NewPersistentRunHistory(store)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = history.Close() }()

	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	if _, generation, _, err := history.ClearSnapshot("a"); err != nil || generation != 1 {
		t.Fatalf("clear generation = %d err %v, want 1", generation, err)
	}
	entries, nextID, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := entries["a"]
	if !ok || len(entry.Records) != 0 || entry.Generation != 1 {
		t.Fatalf("cleared entry not persisted synchronously: %+v entries=%+v", entry, entries)
	}
	if nextID == 0 {
		t.Fatal("next id metadata was not persisted")
	}
	history.Remove("a")
	entries, _, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := entries["a"]; ok {
		t.Fatalf("removed history still persisted: %+v", entries)
	}
}

func TestPersistentRunHistoryRetriesFailedWriteAndSnapshotFlushes(t *testing.T) {
	kv, err := storage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "automation-history.db"), runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: failing}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	failing.fail.Store(true)
	if err := history.Flush(); err == nil {
		t.Fatal("injected write failure was not returned")
	}
	if got := history.List("a"); len(got) != 1 {
		t.Fatalf("memory history changed after failed write: %+v", got)
	}
	failing.fail.Store(false)
	// Snapshot must flush the requeued dirty entry before opening the read transaction.
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	entries, _, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries["a"].Records) != 1 {
		t.Fatalf("dirty record not persisted after flush/snapshot: %+v", entries)
	}
	history.ClearAll()
	entries, _, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("ClearAll left persisted entries: %+v", entries)
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPersistentRunHistoryClearFailureRestoresStateAndRetries(t *testing.T) {
	kv, err := storage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "automation-history.db"), runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: failing}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = history.Close() }()
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginManual, Outcome: AutomationOutcomeFailure})
	history.Record(AutomationRun{AutomationID: "b", TriggerName: "sunset", Origin: AutomationOriginSun, Outcome: AutomationOutcomeSuccess})
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}

	failing.fail.Store(true)
	if _, _, _, err := history.ClearSnapshot("a"); err == nil {
		t.Fatal("single clear concealed persistence failure")
	}
	if got := history.List("a"); len(got) != 2 || history.Generation("a") != 0 {
		t.Fatalf("single clear failure changed memory: %+v gen %d", got, history.Generation("a"))
	}
	if got := history.Summary("a"); got.Total != 2 {
		t.Fatalf("single clear failure changed summary: %+v", got)
	}
	if _, err := history.ClearAllSnapshot(); err == nil {
		t.Fatal("clear-all concealed persistence failure")
	}
	if len(history.List("a")) != 2 || len(history.List("b")) != 1 {
		t.Fatalf("clear-all failure lost memory records: a=%+v b=%+v", history.List("a"), history.List("b"))
	}
	if runs, automations := history.Totals(); runs != 3 || automations != 2 {
		t.Fatalf("clear-all failure totals = %d/%d, want 3/2", runs, automations)
	}
	entries, _, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries["a"].Records) != 2 || len(entries["b"].Records) != 1 {
		t.Fatalf("failed clear changed persisted entries: %+v", entries)
	}

	failing.fail.Store(false)
	result, err := history.ClearAllSnapshot()
	if err != nil {
		t.Fatalf("retry clear-all: %v", err)
	}
	if result.Runs != 3 || result.Automations != 2 {
		t.Fatalf("retried clear result = %+v, want 3 runs across 2 automations", result)
	}
	if runs, automations := history.Totals(); runs != 0 || automations != 0 {
		t.Fatalf("totals after retry = %d/%d, want 0/0", runs, automations)
	}
	entries, _, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("retry left persisted entries: %+v", entries)
	}
}

func TestRunHistoryStoreAtomicResetRejectsFailureWithoutPartialDelete(t *testing.T) {
	kv, err := storage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "automation-history.db"), runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: failing}
	if err := store.write(map[string]storedAutomationHistory{
		"a": {Records: []AutomationRun{{ID: 1, AutomationID: "a", TriggerName: "action", At: time.Now().UTC(), Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess}}, Generation: 1},
	}, nil, 5); err != nil {
		t.Fatal(err)
	}
	failing.fail.Store(true)
	if err := store.reset(9); err == nil {
		t.Fatal("reset concealed persistence failure")
	}
	entries, nextID, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries["a"].Records) != 1 || entries["a"].Generation != 1 || nextID != 5 {
		t.Fatalf("failed reset changed stored data: entries=%+v nextID=%d", entries, nextID)
	}
	failing.fail.Store(false)
	if err := store.reset(9); err != nil {
		t.Fatal(err)
	}
	entries, nextID, err = store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || nextID != 9 {
		t.Fatalf("reset retry = entries=%+v nextID=%d", entries, nextID)
	}
}

func TestPersistentRunHistoryRejectsClosedFlush(t *testing.T) {
	store, err := OpenRunHistoryStoreAt(filepath.Join(t.TempDir(), "automation-history.db"))
	if err != nil {
		t.Fatal(err)
	}
	history, err := NewPersistentRunHistory(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
	if err := history.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := history.Flush(); !errors.Is(err, errRunHistoryClosed) {
		t.Fatalf("Flush after Close = %v, want %v", err, errRunHistoryClosed)
	}
}

func TestPersistentRunHistoryApplyLoadedEnforcesCapsAndValidity(t *testing.T) {
	store, err := OpenRunHistoryStoreAt(filepath.Join(t.TempDir(), "automation-history.db"))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	records := func(id string, count int, generation uint64) []AutomationRun {
		out := make([]AutomationRun, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, AutomationRun{
				ID: uint64(i + 1), AutomationID: id, TriggerName: "action",
				At: base.Add(time.Duration(i) * time.Second), Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess,
				Generation: generation,
			})
		}
		return out
	}
	if err := store.write(map[string]storedAutomationHistory{
		"a": {Records: records("a", 3, 2), Generation: 2},
		"b": {Records: append(records("b", 2, 0), AutomationRun{ID: 99, AutomationID: "wrong", TriggerName: "bad", At: base, Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess}), Generation: 0},
		"c": {Records: []AutomationRun{{ID: 7, AutomationID: "c", TriggerName: "bad", At: base, Origin: "future", Outcome: AutomationOutcomeSuccess}}, Generation: 0},
	}, nil, 99); err != nil {
		t.Fatal(err)
	}
	history, err := NewPersistentRunHistory(store, WithRunHistoryLimits(2, 3))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = history.Close() }()
	if got := history.List("a"); len(got) != 2 || got[0].ID != 2 || got[1].ID != 3 {
		t.Fatalf("a trimmed records = %+v", got)
	}
	if got := history.Generation("a"); got != 2 {
		t.Fatalf("a generation = %d, want 2", got)
	}
	if got := history.List("b"); len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("b records = %+v", got)
	}
	if got := history.List("c"); len(got) != 0 {
		t.Fatalf("invalid c records = %+v", got)
	}
	// Global cap 3 evicts the oldest record (a's ID 2, then a's ID 3 or b's based on time).
	total := len(history.List("a")) + len(history.List("b")) + len(history.List("c"))
	if total > 3 {
		t.Fatalf("global cap exceeded: %d records", total)
	}
	if history.nextID.Load() < 99 {
		t.Fatalf("nextID = %d, want >= 99 from loaded metadata", history.nextID.Load())
	}
	// Flush any cap corrections and reload to prove persisted state stays bounded.
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}
	entries, _, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	loaded := 0
	for _, entry := range entries {
		loaded += len(entry.Records)
	}
	if loaded > 3 {
		t.Fatalf("persisted records = %d, want <= 3 after cap enforcement", loaded)
	}
	if got := entries["a"].Generation; got != 2 {
		t.Fatalf("persisted a generation = %d, want 2", got)
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPersistentRunHistoryCompactFlushesAndPreservesRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	store, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	history.Record(AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess,
	})
	if _, err := history.Compact(); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if got := history.List("a"); len(got) != 1 {
		t.Fatalf("records after compact = %+v", got)
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedStore, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewPersistentRunHistory(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.List("a"); len(got) != 1 {
		t.Fatalf("records after reopen = %+v", got)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPersistentRunHistoryClearAllFailurePreservesGenerationsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	kv, err := storage.NewBoltKeyValueDatabase(path, runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: failing}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	history.Record(AutomationRun{AutomationID: "b", TriggerName: "sunset", Origin: AutomationOriginSun, Outcome: AutomationOutcomeSuccess})
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, generation, _, err := history.ClearSnapshot("a"); err != nil || generation != 1 {
		t.Fatalf("clear a generation = %d err %v", generation, err)
	}
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginManual, Outcome: AutomationOutcomeFailure})
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}

	failing.fail.Store(true)
	if _, err := history.ClearAllSnapshot(); err == nil {
		t.Fatal("clear-all concealed persistence failure")
	}
	if got := history.Generation("a"); got != 1 {
		t.Fatalf("generation after failed clear-all = %d, want restored 1", got)
	}
	if got := history.List("a"); len(got) != 1 || got[0].Generation != 1 {
		t.Fatalf("restored a records = %+v, want generation 1 record", got)
	}
	if got := history.List("b"); len(got) != 1 || got[0].Generation != 0 {
		t.Fatalf("restored b records = %+v, want generation 0 record", got)
	}
	entries, _, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if entries["a"].Generation != 1 || len(entries["a"].Records) != 1 || entries["a"].Records[0].Generation != 1 {
		t.Fatalf("failed clear-all changed persisted a: %+v", entries["a"])
	}
	if entries["b"].Generation != 0 || len(entries["b"].Records) != 1 {
		t.Fatalf("failed clear-all changed persisted b: %+v", entries["b"])
	}

	failing.fail.Store(false)
	if err := history.Close(); err != nil {
		t.Fatalf("close after failed clear-all: %v", err)
	}
	reopenedStore, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewPersistentRunHistory(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Generation("a"); got != 1 {
		t.Fatalf("reopened generation = %d, want 1", got)
	}
	if got := reopened.List("a"); len(got) != 1 || got[0].Generation != 1 {
		t.Fatalf("reopened a records = %+v", got)
	}
	if got := reopened.List("b"); len(got) != 1 || got[0].Generation != 0 {
		t.Fatalf("reopened b records = %+v", got)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPersistentRunHistoryClearAllUsesSingleResetTransaction(t *testing.T) {
	kv, err := storage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "automation-history.db"), runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	counting := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: counting}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = history.Close() }()
	history.Record(AutomationRun{AutomationID: "a", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}
	counting.batchCalls.Store(0)
	if _, err := history.ClearAllSnapshot(); err != nil {
		t.Fatalf("clear-all: %v", err)
	}
	if calls := counting.batchCalls.Load(); calls != 1 {
		t.Fatalf("clear-all transactions = %d, want 1", calls)
	}
}

func TestPersistentRunHistoryClearAllRollbackKeepsPendingDeletions(t *testing.T) {
	kv, err := storage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "automation-history.db"), runHistoryBucketName)
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingSetKV{KeyValueDatabase: kv}
	store := &RunHistoryStore{kv: failing}
	history, err := NewPersistentRunHistory(store, WithRunHistoryFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	history.Record(AutomationRun{AutomationID: "ghost", TriggerName: "action", Origin: AutomationOriginDevice, Outcome: AutomationOutcomeSuccess})
	if err := history.Flush(); err != nil {
		t.Fatal(err)
	}

	failing.fail.Store(true)
	// Remove fails its synchronous delete; the pending deletion remains dirty.
	history.Remove("ghost")
	if _, err := history.ClearAllSnapshot(); err == nil {
		t.Fatal("clear-all concealed persistence failure")
	}
	failing.fail.Store(false)
	if err := history.Flush(); err != nil {
		t.Fatalf("flush after rollback: %v", err)
	}
	entries, _, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := entries["ghost"]; ok {
		t.Fatalf("pending deletion was lost during clear-all rollback: %+v", entries)
	}
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunHistoryStoreRestoresIntegrationOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-history.db")
	store, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := NewPersistentRunHistory(store)
	if err != nil {
		t.Fatal(err)
	}
	history.Record(AutomationRun{
		AutomationID: "host-1", TriggerName: "inst-air/category",
		Origin: AutomationOriginIntegration, Outcome: AutomationOutcomeSuccess,
	})
	if err := history.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedStore, err := OpenRunHistoryStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewPersistentRunHistory(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	records := reopened.List("host-1")
	if len(records) != 1 || records[0].Origin != AutomationOriginIntegration || records[0].TriggerName != "inst-air/category" {
		t.Fatalf("restored integration record = %+v", records)
	}
}
