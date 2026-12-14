package compaction_test

import (
	"errors"
	"testing"

	"node-herder/internal/storage/compaction"
	"node-herder/utils/storage"
)

func TestOnlineCoordinatorCompactsAllAndTotals(t *testing.T) {
	var order []string
	coordinator := compaction.NewOnlineCoordinator(
		compaction.OnlineDatabase{ID: "one", Label: "One", Compact: func() (storage.CompactionResult, error) {
			order = append(order, "one")
			return storage.CompactionResult{Before: 100, After: 60}, nil
		}},
		compaction.OnlineDatabase{ID: "two", Label: "Two", Compact: func() (storage.CompactionResult, error) {
			order = append(order, "two")
			return storage.CompactionResult{Before: 40, After: 10}, nil
		}},
	)
	results, err := coordinator.CompactAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].ID != "one" || results[1].ID != "two" {
		t.Fatalf("results = %+v", results)
	}
	if results[0].Freed != 40 || results[1].Freed != 30 || results[0].Label != "One" {
		t.Fatalf("freed/labels = %+v", results)
	}
	before, after, freed := compaction.Total(results)
	if before != 140 || after != 70 || freed != 70 {
		t.Fatalf("totals = %d/%d/%d, want 140/70/70", before, after, freed)
	}
	if len(order) != 2 || order[0] != "one" || order[1] != "two" {
		t.Fatalf("order = %v", order)
	}
}

func TestOnlineCoordinatorStopsOnErrorAndPreservesBusy(t *testing.T) {
	thirdCalled := false
	coordinator := compaction.NewOnlineCoordinator(
		compaction.OnlineDatabase{ID: "one", Label: "One", Compact: func() (storage.CompactionResult, error) {
			return storage.CompactionResult{Before: 10, After: 5}, nil
		}},
		compaction.OnlineDatabase{ID: "two", Label: "Two", Compact: func() (storage.CompactionResult, error) {
			return storage.CompactionResult{}, storage.ErrDatabaseBusy
		}},
		compaction.OnlineDatabase{ID: "three", Label: "Three", Compact: func() (storage.CompactionResult, error) {
			thirdCalled = true
			return storage.CompactionResult{}, nil
		}},
	)
	results, err := coordinator.CompactAll()
	if !errors.Is(err, storage.ErrDatabaseBusy) {
		t.Fatalf("error = %v, want ErrDatabaseBusy", err)
	}
	if len(results) != 1 || thirdCalled {
		t.Fatalf("partial results = %+v, thirdCalled = %v", results, thirdCalled)
	}
}

func TestOnlineCoordinatorRejectsInvalidTarget(t *testing.T) {
	coordinator := compaction.NewOnlineCoordinator(compaction.OnlineDatabase{ID: "missing"})
	if _, err := coordinator.CompactAll(); err == nil {
		t.Fatal("invalid target was accepted")
	}
	var nilCoordinator *compaction.OnlineCoordinator
	if _, err := nilCoordinator.CompactAll(); err == nil {
		t.Fatal("nil coordinator was accepted")
	}
}
