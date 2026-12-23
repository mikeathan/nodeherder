package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const eventSchemaVersion = 1

type eventStore struct {
	mu            sync.Mutex
	dir           string
	eventsDir     string
	snapshotsDir  string
	retention     time.Duration
	maxEvents     int
	maxMediaBytes int64
	minFreeBytes  int64
	invalidLogged map[string]bool
}

type eventStoreStats struct {
	Events       int     `json:"events"`
	MediaMB      float64 `json:"mediaMB"`
	DiskFreeMB   float64 `json:"diskFreeMB"`
	LowDisk      bool    `json:"lowDisk"`
	RetentionH   int     `json:"retentionHours"`
	MaxEvents    int     `json:"maxEvents"`
	MediaQuotaMB int     `json:"mediaQuotaMB"`
}

func newEventStore(dir string, retention time.Duration, maxEvents int, maxMediaBytes, minFreeBytes int64) (*eventStore, error) {
	if dir == "" {
		return nil, fmt.Errorf("empty event data dir")
	}
	store := &eventStore{
		dir:           dir,
		eventsDir:     filepath.Join(dir, "events"),
		snapshotsDir:  filepath.Join(dir, "snapshots"),
		retention:     retention,
		maxEvents:     maxEvents,
		maxMediaBytes: maxMediaBytes,
		minFreeBytes:  minFreeBytes,
		invalidLogged: map[string]bool{},
	}
	for _, path := range []string{store.dir, store.eventsDir, store.snapshotsDir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *eventStore) eventPath(id int64) string {
	return filepath.Join(s.eventsDir, strconv.FormatInt(id, 10)+".json")
}

func (s *eventStore) snapshotPath(id int64) string {
	return filepath.Join(s.snapshotsDir, strconv.FormatInt(id, 10)+".jpg")
}

func (s *eventStore) SaveEvent(event motionEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeFileAtomic(s.eventPath(event.ID), data)
}

func (s *eventStore) SaveSnapshot(id int64, snapshot []byte) error {
	if len(snapshot) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeFileAtomic(s.snapshotPath(id), snapshot)
}

func (s *eventStore) LoadSnapshot(id int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.ReadFile(s.snapshotPath(id))
}

func (s *eventStore) DeleteEvent(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.eventPath(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(s.snapshotPath(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *eventStore) DeleteAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, dir := range []string{s.eventsDir, s.snapshotsDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func (s *eventStore) LoadEvents() ([]motionEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadEventsLocked()
}

func (s *eventStore) loadEventsLocked() ([]motionEvent, error) {
	entries, err := os.ReadDir(s.eventsDir)
	if err != nil {
		return nil, err
	}
	var events []motionEvent
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.eventsDir, entry.Name()))
		if err != nil {
			continue
		}
		var event motionEvent
		if err := json.Unmarshal(data, &event); err != nil || event.ID == 0 {
			if !s.invalidLogged[entry.Name()] {
				s.invalidLogged[entry.Name()] = true
				log.Printf("storage: ignoring invalid event file %s", entry.Name())
			}
			continue
		}
		if event.SchemaVersion == 0 {
			event.SchemaVersion = eventSchemaVersion
		}
		if event.Type == "" {
			event.Type = "motion"
		}
		if event.Source == "" {
			event.Source = "motion"
		}
		events = append(events, event)
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Time.Equal(events[j].Time) {
			return events[i].ID < events[j].ID
		}
		return events[i].Time.Before(events[j].Time)
	})
	return events, nil
}

// Cleanup removes expired events, events over the count limit, and oldest events
// over the media quota. It returns the IDs removed.
func (s *eventStore) Cleanup(now time.Time) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, err := s.loadEventsLocked()
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, nil
	}
	remove := map[int64]bool{}
	remaining := make([]motionEvent, 0, len(events))
	if s.retention > 0 {
		cutoff := now.Add(-s.retention)
		for _, event := range events {
			if event.Time.Before(cutoff) {
				remove[event.ID] = true
			} else {
				remaining = append(remaining, event)
			}
		}
	} else {
		remaining = append(remaining, events...)
	}
	if s.maxEvents > 0 && len(remaining) > s.maxEvents {
		extra := len(remaining) - s.maxEvents
		for _, event := range remaining[:extra] {
			remove[event.ID] = true
		}
		remaining = remaining[extra:]
	}
	sizeOf := func(event motionEvent) int64 {
		info, err := os.Stat(s.snapshotPath(event.ID))
		if err != nil {
			return 0
		}
		return info.Size()
	}
	if s.maxMediaBytes > 0 {
		total := int64(0)
		for _, event := range remaining {
			total += sizeOf(event)
		}
		keepFrom := 0
		for total > s.maxMediaBytes && keepFrom < len(remaining) {
			total -= sizeOf(remaining[keepFrom])
			remove[remaining[keepFrom].ID] = true
			keepFrom++
		}
	}
	if s.minFreeBytes > 0 {
		if free, err := diskFreeBytes(s.dir); err == nil && free < s.minFreeBytes {
			need := s.minFreeBytes - free
			for _, event := range remaining {
				if need <= 0 {
					break
				}
				if remove[event.ID] {
					continue
				}
				size := sizeOf(event)
				if size == 0 {
					size = 1
				}
				remove[event.ID] = true
				need -= size
			}
			log.Printf("storage: low disk guard active (free=%.1fMB min=%.1fMB)", float64(free)/(1024*1024), float64(s.minFreeBytes)/(1024*1024))
		}
	}
	var removed []int64
	for id := range remove {
		_ = os.Remove(s.eventPath(id))
		_ = os.Remove(s.snapshotPath(id))
		removed = append(removed, id)
	}
	sort.Slice(removed, func(i, j int) bool { return removed[i] < removed[j] })
	if len(removed) > 0 {
		log.Printf("storage: cleanup removed %d event(s) (retention=%s maxEvents=%d maxMediaMB=%.1f)",
			len(removed), s.retention, s.maxEvents, float64(s.maxMediaBytes)/(1024*1024))
	}
	return removed, nil
}

func (s *eventStore) UpdateLimits(retention time.Duration, maxEvents int, maxMediaBytes, minFreeBytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if retention > 0 {
		s.retention = retention
	}
	if maxEvents > 0 {
		s.maxEvents = maxEvents
	}
	if maxMediaBytes > 0 {
		s.maxMediaBytes = maxMediaBytes
	}
	if minFreeBytes > 0 {
		s.minFreeBytes = minFreeBytes
	}
}

func (s *eventStore) Stats() eventStoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, _ := s.loadEventsLocked()
	count := len(events)
	var mediaBytes int64
	if snapshotEntries, err := os.ReadDir(s.snapshotsDir); err == nil {
		for _, entry := range snapshotEntries {
			if info, err := entry.Info(); err == nil && !entry.IsDir() {
				mediaBytes += info.Size()
			}
		}
	}
	free, _ := diskFreeBytes(s.dir)
	return eventStoreStats{
		Events:       count,
		MediaMB:      float64(mediaBytes) / (1024 * 1024),
		DiskFreeMB:   float64(free) / (1024 * 1024),
		LowDisk:      s.minFreeBytes > 0 && free > 0 && free < s.minFreeBytes,
		RetentionH:   int(s.retention / time.Hour),
		MaxEvents:    s.maxEvents,
		MediaQuotaMB: int(s.maxMediaBytes / (1024 * 1024)),
	}
}

func diskFreeBytes(dir string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return int64(stat.Bavail) * int64(stat.Bsize), nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
