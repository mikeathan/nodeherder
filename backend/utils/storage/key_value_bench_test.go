package storage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkDeleteBefore measures the chunked prune with a large expired prefix and a
// retained tail. The timer excludes fixture insertion so the result reflects deletion.
func BenchmarkDeleteBefore(b *testing.B) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		db, err := NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "bench.db"), "metrics")
		if err != nil {
			b.Fatal(err)
		}
		data := make(map[string]any, 20_000)
		const cutoff = "2026-01-02T00:00:00.000000000Z_"
		for n := 0; n < 20_000; n++ {
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Millisecond)
			if n >= 10_000 {
				at = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Millisecond)
			}
			data[fmt.Sprintf("%s_%05d", at.Format("2006-01-02T15:04:05.000000000Z"), n)] = "value"
		}
		if err := db.SetBatch("device", data, func(k string, _ any) ([]byte, []byte, error) {
			return []byte(k), []byte("value"), nil
		}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		deleted, err := db.DeleteBefore([]byte(cutoff+"_"), 10_000)
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}
		if deleted != 10_000 {
			b.Fatalf("deleted %d keys, want 10000", deleted)
		}
		_ = db.Close()
	}
}
