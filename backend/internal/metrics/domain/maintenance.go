package domain

import "time"

// MaintenanceStatus reports the last retention prune and process-lifetime metrics
// counters. Timestamps are local clock values; a zero time means the operation has not
// run in this process. LastError/LastWriteError are bounded categories, not raw storage
// text, so they are safe to expose through health payloads.
type MaintenanceStatus struct {
	LastStartedAt  time.Time
	LastFinishedAt time.Time
	LastError      string

	// WriteCount counts accepted samples, not reports or transactions.
	WriteCount uint64
	// WriteFailures counts failed flushes since process start.
	WriteFailures uint64
	// FlushCount counts committed write transactions.
	FlushCount uint64
	// QueryCount counts repository query calls, not scanned rows.
	QueryCount uint64
	// PrunedReadings counts readings removed by prune or explicit purge.
	PrunedReadings uint64
	// LastWriteAt is zero until the first successful flush.
	LastWriteAt time.Time
	// LastWriteError is a bounded category such as "write_failed".
	LastWriteError string
}
