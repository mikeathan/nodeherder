package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"node-herder/utils"
)

// TokenBlacklist records revoked session tokens until they expire. Entries are keyed by the
// SHA-256 of the token so neither memory dumps nor the optional persistence file hold usable
// tokens. With a persistence path, revocations survive restarts (spec 075 AC-11); persistence
// failures are logged and never prevent a logout.
type TokenBlacklist struct {
	mu           sync.RWMutex
	tokens       map[string]time.Time // token hash -> expiry time
	listeners    map[string]map[uint64]func()
	nextListener uint64
	nextCleanup  time.Time
	path         string     // empty: memory only
	persistMu    sync.Mutex // serialises file writes so the newest snapshot wins
}

// NewTokenBlacklist returns a memory-only blacklist.
func NewTokenBlacklist() *TokenBlacklist {
	return &TokenBlacklist{
		tokens:      make(map[string]time.Time),
		listeners:   make(map[string]map[uint64]func()),
		nextCleanup: time.Now().Add(time.Hour),
	}
}

// NewPersistentTokenBlacklist returns a blacklist that loads unexpired revocations from path
// and rewrites the file on every revocation. A missing file starts empty; an unreadable or
// malformed file is logged and ignored (revocations in it are lost; no session is granted).
func NewPersistentTokenBlacklist(path string) *TokenBlacklist {
	bl := NewTokenBlacklist()
	bl.path = path
	if err := bl.load(time.Now()); err != nil {
		utils.LogWarnf("Revoked sessions file %s could not be read; starting empty: %v", path, err)
	}
	return bl
}

// revocationFile is the on-disk format: token hashes and their expiry, never tokens.
type revocationFile struct {
	Version int                `json:"version"`
	Revoked []revocationRecord `json:"revoked"`
}

type revocationRecord struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (bl *TokenBlacklist) load(now time.Time) error {
	data, err := os.ReadFile(bl.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var file revocationFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	bl.mu.Lock()
	defer bl.mu.Unlock()
	for _, record := range file.Revoked {
		if record.Hash != "" && now.Before(record.Expires) {
			bl.tokens[record.Hash] = record.Expires
		}
	}
	return nil
}

// Add revokes token until expiresAt, notifies transports watching it and, when persistent,
// saves the revocation list.
func (bl *TokenBlacklist) Add(token string, expiresAt time.Time) {
	key := tokenKey(token)
	bl.mu.Lock()
	// Sweep on writes rather than retain an unowned goroutine per provider.
	if now := time.Now(); !now.Before(bl.nextCleanup) {
		bl.cleanupLocked(now)
		bl.nextCleanup = now.Add(time.Hour)
	}
	bl.tokens[key] = expiresAt
	callbacks := bl.listeners[key]
	delete(bl.listeners, key)
	bl.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
	bl.persist()
}

// persist writes the current unexpired revocations atomically (temp file + rename, mode 0600).
// The snapshot is taken while holding persistMu, so whichever concurrent logout writes last
// writes a list that already contains every earlier revocation.
func (bl *TokenBlacklist) persist() {
	if bl.path == "" {
		return
	}
	bl.persistMu.Lock()
	defer bl.persistMu.Unlock()
	now := time.Now()
	bl.mu.RLock()
	records := make([]revocationRecord, 0, len(bl.tokens))
	for hash, expires := range bl.tokens {
		if now.Before(expires) {
			records = append(records, revocationRecord{Hash: hash, Expires: expires.UTC()})
		}
	}
	bl.mu.RUnlock()
	data, err := json.Marshal(revocationFile{Version: 1, Revoked: records})
	if err == nil {
		err = writeFileAtomic(bl.path, data)
	}
	if err != nil {
		utils.LogWarnf("Revoked sessions could not be saved to %s; revocations made now last until restart: %v", bl.path, err)
	}
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".revoked-sessions-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// IsBlacklisted reports whether token has been revoked.
func (bl *TokenBlacklist) IsBlacklisted(token string) bool {
	bl.mu.RLock()
	defer bl.mu.RUnlock()

	_, exists := bl.tokens[tokenKey(token)]
	return exists
}

func (bl *TokenBlacklist) cleanupLocked(now time.Time) {
	for token, expiresAt := range bl.tokens {
		if now.After(expiresAt) {
			delete(bl.tokens, token)
		}
	}
}

// OnRevoke observes a token until revoked or canceled. Callbacks run outside the
// blacklist lock and must return promptly; the owner must call the returned cleanup.
func (bl *TokenBlacklist) OnRevoke(token string, callback func()) func() {
	key := tokenKey(token)
	bl.mu.Lock()
	if _, revoked := bl.tokens[key]; revoked {
		bl.mu.Unlock()
		callback()
		return func() {}
	}
	bl.nextListener++
	id := bl.nextListener
	if bl.listeners[key] == nil {
		bl.listeners[key] = make(map[uint64]func())
	}
	bl.listeners[key][id] = callback
	bl.mu.Unlock()
	return func() {
		bl.mu.Lock()
		defer bl.mu.Unlock()
		delete(bl.listeners[key], id)
		if len(bl.listeners[key]) == 0 {
			delete(bl.listeners, key)
		}
	}
}
