package domain

import "time"

// Migration states reported by MaintenanceStatus.
const (
	// MigrationStatePending means the background v1-to-v2 copy is still running.
	MigrationStatePending = "pending"
	// MigrationStateComplete means v2 is authoritative and no copy is outstanding.
	MigrationStateComplete = "complete"
	// MigrationStateFailed means the copy stopped and v1 remains authoritative.
	MigrationStateFailed = "failed"
	// MigrationStateCanceled means shutdown interrupted an outstanding copy.
	MigrationStateCanceled = "canceled"
)

// Rollup generation states reported by MaintenanceStatus.
const (
	// RollupStateDisabled means no rollup worker is configured (tests and lightweight hosts).
	RollupStateDisabled = "disabled"
	// RollupStateBackfilling means completed windows are still being persisted.
	RollupStateBackfilling = "backfilling"
	// RollupStateReady means the watermark is within one window of the clock.
	RollupStateReady = "ready"
	// RollupStateFailed means the worker stopped advancing and queries must fall back to raw.
	RollupStateFailed = "failed"
)

// MaintenanceStatus reports the last retention prune, the v1-to-v2 migration state and
// process-lifetime metrics counters. Timestamps are local clock values; a zero time means
// the operation has not run in this process. LastError/LastWriteError/MigrationError are
// bounded categories, not raw storage text, so they are safe to expose through health
// payloads.
type MaintenanceStatus struct {
	LastStartedAt  time.Time
	LastFinishedAt time.Time
	LastError      string

	// WriteCount counts committed samples, not reports or transactions.
	WriteCount uint64
	// WriteFailures counts failed flushes since process start.
	WriteFailures uint64
	// FlushCount counts committed write transactions.
	FlushCount uint64
	// QueryCount counts repository query calls, not scanned rows.
	QueryCount uint64
	// PrunedReadings counts logical readings removed by prune or explicit purge. While the
	// v1 layout remains authoritative only v1 keys are counted; after migration only v2.
	PrunedReadings uint64
	// LastWriteAt is zero until the first successful flush.
	LastWriteAt time.Time
	// LastWriteError is a bounded category such as "write_failed".
	LastWriteError string
	// MigrationState is one of the MigrationState* values, or empty before a copy starts.
	MigrationState string
	// MigrationError is a bounded category such as "migration_failed".
	MigrationError string

	// RollupState is one of the RollupState* values.
	RollupState string
	// RollupThrough is the end of the newest completed rollup window, or zero when
	// rollups have not advanced yet.
	RollupThrough time.Time
	// RollupFailures counts failed rollup catch-up attempts since process start; one attempt
	// may cover several windows.
	RollupFailures uint64
	// RollupError is a bounded category such as "rollup_failed".
	RollupError string
}
