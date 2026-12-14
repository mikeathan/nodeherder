package automations

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"node-herder/utils"
	"node-herder/utils/storage"
)

const (
	runHistoryBaseFilename = "automation-history.db"
	runHistoryBucketName   = "automation_history"
	// runHistoryMetaKey is a reserved root key; automation ids are validated device ids
	// and cannot begin with a NUL byte.
	runHistoryMetaKey = "\x00meta"
)

// storedAutomationHistory is one automation's bounded history persisted as JSON.
type storedAutomationHistory struct {
	Records    []AutomationRun `json:"records"`
	Generation uint64          `json:"generation"`
}

// storedRunHistoryMeta stores the next run id across restarts so ids stay monotonic
// even after clear/delete operations.
type storedRunHistoryMeta struct {
	NextID uint64 `json:"nextId"`
}

// RunHistoryStore persists bounded automation run history in DATA_DIR/automation-history.db.
// Root keys are automation ids; the reserved meta key carries the next-id counter. It is
// safe for concurrent use because bbolt serialises transactions; the recorder serialises
// writes through one flush worker.
type RunHistoryStore struct {
	kv storage.KeyValueDatabase

	beforeMu       sync.RWMutex
	beforeSnapshot func() error
}

// OpenRunHistoryStore opens the production automation history database under DATA_DIR.
func OpenRunHistoryStore() (*RunHistoryStore, error) {
	return OpenRunHistoryStoreAt(filepath.Join(utils.GetDataDir(), runHistoryBaseFilename))
}

// OpenRunHistoryStoreAt opens an automation history database at an explicit path; tests
// use this to keep every case isolated.
func OpenRunHistoryStoreAt(filename string) (*RunHistoryStore, error) {
	kv, err := storage.NewBoltKeyValueDatabase(filename, runHistoryBucketName)
	if err != nil {
		return nil, err
	}
	return &RunHistoryStore{kv: kv}, nil
}

// setBeforeSnapshot installs the recorder flush hook used before a backup
// snapshot so the archived file includes pending write-behind records.
func (s *RunHistoryStore) setBeforeSnapshot(flush func() error) {
	s.beforeMu.Lock()
	s.beforeSnapshot = flush
	s.beforeMu.Unlock()
}

// load reads every stored automation entry and the next-id metadata. Malformed entries
// are skipped with a warning so one corrupt value cannot prevent startup; the caller
// validates and bounds the records it applies.
func (s *RunHistoryStore) load() (map[string]storedAutomationHistory, uint64, error) {
	entries := make(map[string]storedAutomationHistory)
	var meta storedRunHistoryMeta
	err := s.kv.GetAll(func(key, value []byte) error {
		if string(key) == runHistoryMetaKey {
			if err := json.Unmarshal(value, &meta); err != nil {
				utils.LogWarnf("automation history: ignoring invalid metadata: %v", err)
			}
			return nil
		}
		id := string(key)
		if id == "" {
			return nil
		}
		var stored storedAutomationHistory
		if err := json.Unmarshal(value, &stored); err != nil {
			utils.LogWarnf("automation history: skipping corrupt entry %q: %v", id, err)
			return nil
		}
		entries[id] = stored
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return entries, meta.NextID, nil
}

// write updates or deletes entries and stores the next-id metadata. Updates are written
// before the meta value; a partial failure leaves enough state for the next retry to
// converge because each entry is a complete per-automation snapshot.
func (s *RunHistoryStore) write(updates map[string]storedAutomationHistory, deletes []string, nextID uint64) error {
	for _, id := range deletes {
		if err := s.kv.DeleteKey([]byte(id)); err != nil {
			return fmt.Errorf("delete automation history %q: %w", id, err)
		}
	}
	for id, entry := range updates {
		encoded, err := json.Marshal(entry)
		if err != nil {
			return fmt.Errorf("encode automation history %q: %w", id, err)
		}
		if err := s.kv.Set([]byte(id), encoded); err != nil {
			return fmt.Errorf("write automation history %q: %w", id, err)
		}
	}
	metadata, err := json.Marshal(storedRunHistoryMeta{NextID: nextID})
	if err != nil {
		return fmt.Errorf("encode automation history metadata: %w", err)
	}
	if err := s.kv.Set([]byte(runHistoryMetaKey), metadata); err != nil {
		return fmt.Errorf("write automation history metadata: %w", err)
	}
	return nil
}

// reset deletes every stored automation entry and writes the next-id metadata. It is
// used by ClearAll and leaves the database empty rather than accumulating stale keys.
func (s *RunHistoryStore) reset(nextID uint64) error {
	var keys [][]byte
	if err := s.kv.GetAll(func(key, _ []byte) error {
		keys = append(keys, append([]byte(nil), key...))
		return nil
	}); err != nil {
		return err
	}
	for _, key := range keys {
		if err := s.kv.DeleteKey(key); err != nil {
			return fmt.Errorf("reset automation history key %q: %w", string(key), err)
		}
	}
	metadata, err := json.Marshal(storedRunHistoryMeta{NextID: nextID})
	if err != nil {
		return fmt.Errorf("encode automation history metadata: %w", err)
	}
	if err := s.kv.Set([]byte(runHistoryMetaKey), metadata); err != nil {
		return fmt.Errorf("write automation history metadata: %w", err)
	}
	return nil
}

// Snapshot flushes pending recorder writes and opens a consistent read view of the
// automation history database for backup.
func (s *RunHistoryStore) Snapshot() (storage.Snapshot, error) {
	s.beforeMu.RLock()
	flush := s.beforeSnapshot
	s.beforeMu.RUnlock()
	if flush != nil {
		if err := flush(); err != nil {
			return storage.Snapshot{}, fmt.Errorf("flush automation history before snapshot: %w", err)
		}
	}
	return s.kv.Snapshot()
}

// Close releases the database file. Callers must stop the recorder before closing.
func (s *RunHistoryStore) Close() error {
	return s.kv.Close()
}

// Compact rewrites the open automation history database in place, keeping current entries.
func (s *RunHistoryStore) Compact() (storage.CompactionResult, error) {
	return s.kv.Compact()
}

// Compact flushes pending write-behind records and rewrites the persistent history
// database in place. It returns an error when history is in memory (not persistent).
func (h *RunHistory) Compact() (storage.CompactionResult, error) {
	if h == nil || h.store == nil {
		return storage.CompactionResult{}, errors.New("automation run history is not persistent")
	}
	if err := h.Flush(); err != nil {
		return storage.CompactionResult{}, fmt.Errorf("flush automation run history before compaction: %w", err)
	}
	return h.store.Compact()
}
