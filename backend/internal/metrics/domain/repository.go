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

	Prune(expireAt time.Duration) error

	// Maintenance reports the last prune outcome. It is read-only and safe to call
	// while metrics writes or another prune are in flight.
	Maintenance() MaintenanceStatus

	// DeleteBefore removes stored readings strictly before cutoff. The explicit cutoff keeps
	// a caller from clearing recent data through a relative window by accident.
	DeleteBefore(cutoff time.Time) error

	// Snapshot opens a consistent read view of the stored readings for backup.
	Snapshot() (storage.Snapshot, error)

	Close() error
}
