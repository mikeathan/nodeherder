package domain

import (
	"node-herder/models/devices"
	"node-herder/utils/storage"
	"time"
)

type CachedEntry struct {
	ExposeName string
	Timestamp  time.Time
	Value      []byte
}

type Repository interface {
	Store(id string, data map[string]any) error

	ViewDeviceTimeRange(device *devices.Device, from time.Time, to time.Time) (*DeviceMetricsResult, error)

	QueryDevice(deviceID string, from, to time.Time, filters []MetricFilter, collectors map[string]ExposeResult) (*DeviceMetricsResult, error)

	// RollupThrough reports the exclusive end of the newest persisted rollup window.
	// False means rollups are unavailable and history must read raw samples.
	RollupThrough() (time.Time, bool)

	// RollupFrom reports the earliest rollup bucket still retained. Queries starting
	// earlier must be marked partial because retention removed those aggregates.
	RollupFrom() (time.Time, bool)

	// QueryRollups scans persisted numeric rollup buckets for the requested exposes. The
	// resolution must be RollupResolutionMinute or RollupResolutionHour; missing buckets
	// are empty results, not errors.
	QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]ExposeResult) error

	Prune(expireAt time.Duration) error

	// Maintenance reports the last prune outcome. It is read-only and safe to call
	// while metrics writes or another prune are in flight.
	Maintenance() MaintenanceStatus

	// DeleteBefore removes stored readings strictly before cutoff. The explicit cutoff keeps
	// a caller from clearing recent data through a relative window by accident.
	DeleteBefore(cutoff time.Time) error

	// Snapshot opens a consistent read view of the stored readings for backup.
	Snapshot() (storage.Snapshot, error)

	// Compact flushes pending samples and rewrites the metrics database file so freed
	// pages leave the file. Reads, writes and snapshots block the swap; the result
	// reports the file size before and after.
	Compact() (storage.CompactionResult, error)

	Close() error
}
