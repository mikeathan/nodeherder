package domain

import (
	"testing"
	"time"

	"node-herder/utils"
)

func TestGetTimestampFromkey(t *testing.T) {
	keys := NewTimestampedKeyGenerator(utils.NewRealClock())
	at := time.Date(2026, 3, 29, 1, 30, 0, 123456789, time.UTC)

	got, err := keys.GetTimestampFromkey(keys.CreateKeyFromTimestamp("device-1", at))
	if err != nil || !got.Equal(at) {
		t.Fatalf("round trip = %v, %v; want %v", got, err, at)
	}
	// Spec 075 AC-21: corrupt short keys return an error instead of panicking.
	for _, key := range [][]byte{nil, []byte(""), []byte("2026-03-29T01:30"), []byte("x_device")} {
		if _, err := keys.GetTimestampFromkey(key); err == nil {
			t.Errorf("GetTimestampFromkey(%q) returned no error", key)
		}
	}
}
