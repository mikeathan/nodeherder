package systemhealth

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageUsageProviderReportsSizesRetentionAndCache(t *testing.T) {
	dataDir := t.TempDir()
	logsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "metrics.db"), make([]byte, 12), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "hub.log"), make([]byte, 7), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "automation-history.db"), make([]byte, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "integrations.db"), make([]byte, 6), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "device-providers"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "device-providers", "integrations.db"), make([]byte, 4), 0o600); err != nil {
		t.Fatal(err)
	}

	provider := NewStorageUsageProvider(dataDir, logsDir, func() int { return 10 }, 3)
	first := provider.Usage()
	if first.MetricsRetentionDays != 10 || first.PositionsRetentionDays != 3 {
		t.Fatalf("retention = %+v", first)
	}
	if len(first.Entries) != 10 || first.Entries[0].Bytes != 12 || first.Entries[2].Bytes != 7 {
		t.Fatalf("entries = %+v", first.Entries)
	}
	byID := map[string]StorageEntry{}
	for _, entry := range first.Entries {
		byID[entry.ID] = entry
	}
	if byID["automation-history"].Bytes != 5 || byID["devices"].Bytes != 0 || byID["integrations"].Bytes != 6 || byID["device-providers"].Bytes != 4 {
		t.Fatalf("database entries = %+v", first.Entries)
	}
	if first.DataDirBytes < 12 || first.DiskTotalBytes == 0 {
		t.Fatalf("usage = %+v", first)
	}

	// The cache must hide a change inside the window, then reflect it after expiry.
	if err := os.WriteFile(filepath.Join(logsDir, "second.log"), make([]byte, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	if second := provider.Usage(); second.Entries[2].Bytes != 7 {
		t.Fatalf("cached logs bytes = %d, want 7", second.Entries[2].Bytes)
	}
	provider.cacheTTL = 0
	if refreshed := provider.Usage(); refreshed.Entries[2].Bytes != 12 {
		t.Fatalf("refreshed logs bytes = %d, want 12", refreshed.Entries[2].Bytes)
	}
}

func TestStorageUsageProviderUsesInjectedClock(t *testing.T) {
	provider := NewStorageUsageProvider(t.TempDir(), t.TempDir(), func() int { return 1 }, 1)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	provider.now = func() time.Time { return now }
	if usage := provider.Usage(); usage.LowDisk {
		t.Fatal("a normal disk was reported low")
	}
}

func TestStatBytesClampsOverflow(t *testing.T) {
	if got := statBytes(math.MaxUint64, 4096); got != math.MaxInt64 {
		t.Fatalf("overflowing block count = %d, want MaxInt64", got)
	}
	if got := statBytes(8, 512); got != 4096 {
		t.Fatalf("statBytes(8, 512) = %d, want 4096", got)
	}
	if got := statBytes(8, 0); got != 0 {
		t.Fatalf("statBytes with a zero block size = %d, want 0", got)
	}
}

func TestIsLowDisk(t *testing.T) {
	for _, tt := range []struct {
		free, total int64
		want        bool
	}{
		{5, 100, false},
		{4, 100, true},
		{0, 100, true},
		{100, 0, false},
	} {
		if got := isLowDisk(tt.free, tt.total); got != tt.want {
			t.Fatalf("isLowDisk(%d, %d) = %t, want %t", tt.free, tt.total, got, tt.want)
		}
	}
}
