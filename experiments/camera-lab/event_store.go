package main

import (
	"encoding/json"
	"errors"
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

var errLowDisk = errors.New("disk space is low")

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
	// index and mediaBytes mirror the files on disk so status polling and
	// cleanup never re-read them. The store is the only writer.
	index      map[int64]storedEvent
	mediaBytes int64
}

// storedEvent is the metadata retention and quota decisions need.
type storedEvent struct {
	time          time.Time
	snapshotBytes int64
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
		index:         map[int64]storedEvent{},
	}
	for _, path := range []string{store.dir, store.eventsDir, store.snapshotsDir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return nil, err
		}
	}
	if _, err := store.LoadEvents(); err != nil {
		return nil, err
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
	if err := writeFileAtomic(s.eventPath(event.ID), data); err != nil {
		return err
	}
	entry := s.index[event.ID]
	entry.time = event.Time
	s.index[event.ID] = entry
	return nil
}

// SaveSnapshot refuses new pictures with errLowDisk while disk space is low;
// deleting history would not help when something else fills the disk.
func (s *eventStore) SaveSnapshot(id int64, snapshot []byte) error {
	if len(snapshot) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.index[id]
	if free, err := diskFreeBytes(s.dir); err == nil && free < s.minFreeBytes && entry.snapshotBytes == 0 {
		return errLowDisk
	}
	if err := writeFileAtomic(s.snapshotPath(id), snapshot); err != nil {
		return err
	}
	s.mediaBytes += int64(len(snapshot)) - entry.snapshotBytes
	entry.snapshotBytes = int64(len(snapshot))
	s.index[id] = entry
	return nil
}

func (s *eventStore) LoadSnapshot(id int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.ReadFile(s.snapshotPath(id))
}

func (s *eventStore) DeleteEvent(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteLocked(id)
}

// deleteLocked drops the index entry only once both files are gone, so a failed
// delete is retried by the next cleanup.
func (s *eventStore) deleteLocked(id int64) error {
	for _, path := range []string{s.eventPath(id), s.snapshotPath(id)} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	s.mediaBytes -= s.index[id].snapshotBytes
	delete(s.index, id)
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
	s.index = map[int64]storedEvent{}
	s.mediaBytes = 0
	return nil
}

// LoadEvents reads every event from disk, oldest first, and rebuilds the index.
func (s *eventStore) LoadEvents() ([]motionEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, err := s.loadEventsLocked()
	if err != nil {
		return nil, err
	}
	s.index = make(map[int64]storedEvent, len(events))
	s.mediaBytes = 0
	for _, event := range events {
		entry := storedEvent{time: event.Time}
		if info, err := os.Stat(s.snapshotPath(event.ID)); err == nil {
			entry.snapshotBytes = info.Size()
		}
		s.mediaBytes += entry.snapshotBytes
		s.index[event.ID] = entry
	}
	return events, nil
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
	ids := make([]int64, 0, len(s.index))
	for id := range s.index {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := s.index[ids[i]].time, s.index[ids[j]].time
		if a.Equal(b) {
			return ids[i] < ids[j]
		}
		return a.Before(b)
	})
	var removed []int64
	var firstErr error
	remove := func(id int64) {
		if err := s.deleteLocked(id); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		removed = append(removed, id)
	}

	keepFrom := 0
	if s.retention > 0 {
		cutoff := now.Add(-s.retention)
		for keepFrom < len(ids) && s.index[ids[keepFrom]].time.Before(cutoff) {
			keepFrom++
		}
	}
	if s.maxEvents > 0 {
		keepFrom = max(keepFrom, len(ids)-s.maxEvents)
	}
	for _, id := range ids[:keepFrom] {
		remove(id)
	}

	// Only events with a snapshot free meaningful space; deleting metadata-only
	// events would lose history without helping a full disk.
	need := int64(0)
	if s.maxMediaBytes > 0 {
		need = s.mediaBytes - s.maxMediaBytes
	}
	for _, id := range ids[keepFrom:] {
		if need <= 0 {
			break
		}
		if size := s.index[id].snapshotBytes; size > 0 {
			need -= size
			remove(id)
		}
	}
	if len(removed) > 0 {
		log.Printf("storage: cleanup removed %d event(s) (retention=%s maxEvents=%d maxMediaMB=%.1f)",
			len(removed), s.retention, s.maxEvents, float64(s.maxMediaBytes)/(1024*1024))
	}
	return removed, firstErr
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
	s.minFreeBytes = max(0, minFreeBytes) // zero turns the limit off
}

func (s *eventStore) Stats() eventStoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	free, _ := diskFreeBytes(s.dir)
	return eventStoreStats{
		Events:       len(s.index),
		MediaMB:      float64(s.mediaBytes) / (1024 * 1024),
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
