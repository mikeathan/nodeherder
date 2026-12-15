package systemhealth

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const storageCacheTTL = 30 * time.Second

// StorageUsageProvider walks the data and log directories at most once per
// cache window and shares the result between the storage route and health.
// It never returns paths or file contents.
type StorageUsageProvider struct {
	dataDir                string
	logsDir                string
	metricsRetentionDays   func() int
	positionsRetentionDays int

	now      func() time.Time
	cacheTTL time.Duration

	mu       sync.Mutex
	cached   StorageUsage
	cachedAt time.Time
}

// NewStorageUsageProvider builds a cached usage source. metricsRetentionDays is
// read on each uncached refresh so a saved setting appears without a restart.
func NewStorageUsageProvider(dataDir, logsDir string, metricsRetentionDays func() int, positionsRetentionDays int) *StorageUsageProvider {
	if metricsRetentionDays == nil {
		metricsRetentionDays = func() int { return 0 }
	}
	return &StorageUsageProvider{
		dataDir:                dataDir,
		logsDir:                logsDir,
		metricsRetentionDays:   metricsRetentionDays,
		positionsRetentionDays: positionsRetentionDays,
		now:                    time.Now,
		cacheTTL:               storageCacheTTL,
	}
}

// Invalidate forces the next Usage call to walk the directories again. Maintenance
// actions call it after changing a database file so the UI does not show a stale size.
func (p *StorageUsageProvider) Invalidate() {
	p.mu.Lock()
	p.cachedAt = time.Time{}
	p.mu.Unlock()
}

// Usage returns the cached filesystem report, refreshing it after the cache
// window. One caller performs the walk while others wait for the same result.
func (p *StorageUsageProvider) Usage() StorageUsage {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	if !p.cachedAt.IsZero() && now.Sub(p.cachedAt) < p.cacheTTL {
		return p.cached
	}

	metricsDays := p.metricsRetentionDays()
	usage := StorageUsage{
		MetricsRetentionDays:   metricsDays,
		PositionsRetentionDays: p.positionsRetentionDays,
		Entries: []StorageEntry{
			{ID: "metrics", Label: "Metrics database", Bytes: fileBytes(filepath.Join(p.dataDir, "metrics.db")), RetentionDays: metricsDays},
			{ID: "spatial", Label: "Spatial history", Bytes: fileBytes(filepath.Join(p.dataDir, "spatial.db")), RetentionDays: p.positionsRetentionDays},
			{ID: "logs", Label: "Logs", Bytes: dirBytes(p.logsDir)},
			{ID: "devices", Label: "Device state", Bytes: fileBytes(filepath.Join(p.dataDir, "devices.db"))},
			{ID: "settings", Label: "Hub settings", Bytes: fileBytes(filepath.Join(p.dataDir, "settings.db"))},
			{ID: "assistant", Label: "Assistant conversations", Bytes: fileBytes(filepath.Join(p.dataDir, "assistant.db"))},
			{ID: "observation-summaries", Label: "Observation summaries", Bytes: fileBytes(filepath.Join(p.dataDir, "observation-summaries.db"))},
			{ID: "automation-history", Label: "Automation run history", Bytes: fileBytes(filepath.Join(p.dataDir, "automation-history.db"))},
			{ID: "integrations", Label: "Integrations", Bytes: fileBytes(filepath.Join(p.dataDir, "integrations.db"))},
			{ID: "device-providers", Label: "Device providers", Bytes: fileBytes(filepath.Join(p.dataDir, "device-providers", "integrations.db"))},
		},
	}
	usage.DataDirBytes = dirBytes(p.dataDir)
	var stat syscall.Statfs_t
	if err := syscall.Statfs(p.dataDir, &stat); err == nil {
		usage.DiskFreeBytes = statBytes(stat.Bavail, int64(stat.Bsize))
		usage.DiskTotalBytes = statBytes(stat.Blocks, int64(stat.Bsize))
	}
	usage.LowDisk = isLowDisk(usage.DiskFreeBytes, usage.DiskTotalBytes)

	p.cached = usage
	p.cachedAt = now
	return usage
}

// statBytes converts Statfs block counts without overflowing int64. Values above
// the signed range are clamped; they are far beyond any real disk size.
func statBytes(blocks uint64, blockSize int64) int64 {
	if blockSize <= 0 {
		return 0
	}
	size := uint64(blockSize)
	if blocks > uint64(math.MaxInt64)/size {
		return math.MaxInt64
	}
	return int64(blocks * size) //nolint:gosec // product guarded against int64 overflow above
}

func isLowDisk(free, total int64) bool {
	if total <= 0 {
		return false
	}
	return float64(free)/float64(total) < 0.05
}

func fileBytes(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func dirBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
