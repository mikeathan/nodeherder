package main

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var secretStore struct {
	sync.RWMutex
	values []string
}

// registerSecrets adds raw and common encoded forms so API responses and
// sidecar logs can be scrubbed as a defence in depth.
func registerSecrets(user, password string) {
	candidates := []string{user, password}
	if user != "" || password != "" {
		candidates = append(candidates, url.UserPassword(user, password).String())
		encodedUser, encodedPassword := encodeRTSPUserInfo(user, password)
		candidates = append(candidates, encodedUser, encodedPassword)
		candidates = append(candidates, base64.StdEncoding.EncodeToString([]byte(user+":"+password)))
	}
	// Query escaping produces the same percent-encoding for common special
	// characters, but include it for completeness if it differs.
	if password != "" {
		candidates = append(candidates, url.QueryEscape(password))
	}
	// JSON responses escape quotes/backslashes/control characters; register
	// those encoded forms too because writeJSON redacts after marshaling.
	original := append([]string(nil), candidates...)
	for _, candidate := range original {
		if encoded, err := json.Marshal(candidate); err == nil && len(encoded) >= 2 {
			candidates = append(candidates, string(encoded[1:len(encoded)-1]))
		}
	}
	secretStore.Lock()
	defer secretStore.Unlock()
	seen := map[string]bool{}
	for _, existing := range secretStore.values {
		seen[existing] = true
	}
	for _, candidate := range candidates {
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		secretStore.values = append(secretStore.values, candidate)
	}
	// Longest first avoids replacing a substring before the full value.
	sort.Slice(secretStore.values, func(i, j int) bool {
		return len(secretStore.values[i]) > len(secretStore.values[j])
	})
}

func redactSecrets(value string) string {
	if value == "" {
		return value
	}
	secretStore.RLock()
	values := append([]string(nil), secretStore.values...)
	secretStore.RUnlock()
	for _, secret := range values {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "***")
		}
	}
	return value
}

func clearSecrets() {
	secretStore.Lock()
	secretStore.values = nil
	secretStore.Unlock()
}

const labPasswordIterations = 600_000

// passwordHash is a salted PBKDF2-HMAC-SHA256 hash.
type passwordHash struct {
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

func (h passwordHash) valid() bool { return len(h.Salt) >= 16 && len(h.Hash) == sha256.Size }

func hashPassword(password string) (passwordHash, error) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails; see crypto/rand
	hash, err := pbkdf2.Key(sha256.New, password, salt, labPasswordIterations, sha256.Size)
	return passwordHash{Salt: salt, Hash: hash}, err
}

// passwordVerifier checks the lab password sent with every request. The hash is
// deliberately slow, so a password that passed once is remembered as a MAC under
// a per-process key and later requests cost microseconds.
type passwordVerifier struct {
	expected passwordHash
	macKey   []byte
	accepted atomic.Pointer[[]byte]
	slot     chan struct{} // allows one slow check at a time
	penalty  time.Duration // delay after a wrong password
}

func newPasswordVerifier(expected passwordHash) *passwordVerifier {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return &passwordVerifier{expected: expected, macKey: key, slot: make(chan struct{}, 1), penalty: time.Second}
}

func (v *passwordVerifier) verify(ctx context.Context, password string) bool {
	mac := hmac.New(sha256.New, v.macKey)
	mac.Write([]byte(password))
	sum := mac.Sum(nil)
	remembered := func() bool {
		accepted := v.accepted.Load()
		return accepted != nil && hmac.Equal(*accepted, sum)
	}
	if remembered() {
		return true
	}
	select {
	case v.slot <- struct{}{}:
		defer func() { <-v.slot }()
	case <-ctx.Done():
		return false
	}
	if remembered() {
		return true
	}
	hash, err := pbkdf2.Key(sha256.New, password, v.expected.Salt, labPasswordIterations, sha256.Size)
	if err == nil && subtle.ConstantTimeCompare(hash, v.expected.Hash) == 1 {
		v.accepted.Store(&sum)
		return true
	}
	// Holding the slot limits guessing to about one attempt per second in total.
	sleepContext(ctx, v.penalty)
	return false
}

// requireAuth protects every route with the lab password. The username is
// ignored; startup guarantees that a password is configured.
func (a *App) requireAuth(next http.Handler) http.Handler {
	cfg := a.configSnapshot()
	if !cfg.LabPassword.valid() {
		return next
	}
	verifier := newPasswordVerifier(cfg.LabPassword)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, password, ok := r.BasicAuth()
		if !ok || password == "" || !verifier.verify(r.Context(), password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Camera Lab (any username)", charset="UTF-8"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// Handlers and the restreamer proxy never need the password.
		r.Header.Del("Authorization")
		next.ServeHTTP(w, r)
	})
}

func requireMutation(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return false
	}
	if r.Header.Get("X-Camera-Lab") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing X-Camera-Lab header"})
		return false
	}
	return true
}
