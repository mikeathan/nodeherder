package domain

import "time"

// MaintenanceStatus reports the last retention prune for a metrics repository.
// Timestamps are local clock values; a zero time means the operation has not run
// in this process. LastError is a bounded category, not raw storage text, so it
// is safe to expose through health payloads.
type MaintenanceStatus struct {
	LastStartedAt  time.Time
	LastFinishedAt time.Time
	LastError      string
}
