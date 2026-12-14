package compaction

import (
	"errors"
	"fmt"
	"sync"

	"node-herder/utils/storage"
)

// OnlineDatabase is one online-compactable database target. ID is a bounded stable label
// (for API/UI/health), Label is human-readable, and Compact performs the rewrite through
// the owning database's lifecycle gate.
type OnlineDatabase struct {
	ID      string
	Label   string
	Compact func() (storage.CompactionResult, error)
}

// OnlineResult reports one database's before/after/freed byte counts from CompactAll.
type OnlineResult struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Before int64  `json:"before"`
	After  int64  `json:"after"`
	Freed  int64  `json:"freed"`
}

// OnlineCoordinator compacts registered databases sequentially. It serialises whole
// requests with its own mutex; each database's key-value lifecycle gate still serialises
// the file swap with its readers, writers and snapshots.
type OnlineCoordinator struct {
	mu        sync.Mutex
	databases []OnlineDatabase
}

// NewOnlineCoordinator builds a coordinator over the supplied database targets.
func NewOnlineCoordinator(databases ...OnlineDatabase) *OnlineCoordinator {
	return &OnlineCoordinator{databases: append([]OnlineDatabase(nil), databases...)}
}

// CompactAll compacts every registered database in order and returns per-database and
// aggregate totals. It stops at the first failure and propagates storage.ErrDatabaseBusy
// so callers can distinguish a busy snapshot from a general failure. Each database's
// compaction is atomic and non-destructive; earlier databases remain compacted if a later
// one fails.
func (c *OnlineCoordinator) CompactAll() ([]OnlineResult, error) {
	if c == nil {
		return nil, errors.New("storage compaction is unavailable")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.databases) == 0 {
		return []OnlineResult{}, nil
	}
	results := make([]OnlineResult, 0, len(c.databases))
	for _, database := range c.databases {
		if database.ID == "" || database.Compact == nil {
			return results, fmt.Errorf("invalid compaction target %q", database.ID)
		}
		result, err := database.Compact()
		if err != nil {
			return results, fmt.Errorf("compact %s: %w", database.ID, err)
		}
		results = append(results, OnlineResult{
			ID:     database.ID,
			Label:  database.Label,
			Before: result.Before,
			After:  result.After,
			Freed:  result.Before - result.After,
		})
	}
	return results, nil
}

// Total sums before, after and freed bytes across results.
func Total(results []OnlineResult) (before, after, freed int64) {
	for _, result := range results {
		before += result.Before
		after += result.After
		freed += result.Freed
	}
	return before, after, freed
}
