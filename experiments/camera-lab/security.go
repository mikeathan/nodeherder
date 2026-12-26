package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// registerSecretValue adds one secret that is not a login.
func registerSecretValue(value string) {
	secretStore.Lock()
	defer secretStore.Unlock()
	if value != "" && !slices.Contains(secretStore.values, value) {
		secretStore.values = append(secretStore.values, value)
	}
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

// redactJSON redacts string values only. A camera user called "camera" would
// otherwise rename keys, and a numeric password would break numbers.
func redactJSON(body []byte) []byte {
	if redactSecrets(string(body)) == string(body) {
		return body
	}
	var out bytes.Buffer
	for i := 0; i < len(body); {
		if body[i] != '"' {
			out.WriteByte(body[i])
			i++
			continue
		}
		end := i + 1
		for end < len(body)-1 && body[end] != '"' {
			if body[end] == '\\' {
				end++
			}
			end++
		}
		token := body[i : end+1]
		i = end + 1
		var value string
		isKey := i < len(body) && body[i] == ':' // json.Marshal adds no spaces
		if !isKey && json.Unmarshal(token, &value) == nil {
			if redacted := redactSecrets(value); redacted != value {
				token, _ = json.Marshal(redacted) // a string always encodes
			}
		}
		out.Write(token)
	}
	return out.Bytes()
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

const (
	sessionCookie   = "camera_lab_session"
	sessionLifetime = 30 * 24 * time.Hour
)

// labAuth signs users in with the lab password. The password check is slow by
// design, so it runs only at sign-in; later requests carry a signed cookie.
type labAuth struct {
	password passwordHash
	slot     chan struct{} // allows one password check at a time
	penalty  time.Duration // delay after a wrong password
}

func newLabAuth(password passwordHash) *labAuth {
	return &labAuth{password: password, slot: make(chan struct{}, 1), penalty: time.Second}
}

func (l *labAuth) verifyPassword(ctx context.Context, password string) bool {
	select {
	case l.slot <- struct{}{}:
		defer func() { <-l.slot }()
	case <-ctx.Done():
		return false
	}
	hash, err := pbkdf2.Key(sha256.New, password, l.password.Salt, labPasswordIterations, sha256.Size)
	if err == nil && subtle.ConstantTimeCompare(hash, l.password.Hash) == 1 {
		return true
	}
	// Holding the slot limits guessing to about one attempt per second in total.
	sleepContext(ctx, l.penalty)
	return false
}

// sessionToken signs the expiry with the stored password hash. Sessions thus
// survive a restart, and changing the lab password ends all of them.
func (l *labAuth) sessionToken(expires time.Time) string {
	expiry := strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, l.password.Hash)
	mac.Write([]byte("camera-lab-session:" + expiry))
	return expiry + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (l *labAuth) validSession(r *http.Request, now time.Time) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	expiry, _, _ := strings.Cut(cookie.Value, ".")
	seconds, err := strconv.ParseInt(expiry, 10, 64)
	if err != nil || now.Unix() >= seconds {
		return false
	}
	return hmac.Equal([]byte(cookie.Value), []byte(l.sessionToken(time.Unix(seconds, 0))))
}

func (l *labAuth) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
}

func (l *labAuth) handleLogin(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		serveLoginPage(w, http.StatusOK, "")
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		if !l.verifyPassword(r.Context(), r.PostFormValue("password")) {
			serveLoginPage(w, http.StatusUnauthorized, "That is not the lab password. Use the one from setup, not the camera password.")
			return
		}
		l.setCookie(w, r, l.sessionToken(time.Now().Add(sessionLifetime)), int(sessionLifetime.Seconds()))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func serveLoginPage(w http.ResponseWriter, status int, message string) {
	page, err := webFiles.ReadFile("login.html")
	if err != nil {
		http.Error(w, "login page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(bytes.Replace(page, []byte("{{message}}"), []byte(html.EscapeString(message)), 1))
}

// requireAuth protects every route with the lab password. Startup guarantees
// that a password is configured.
func (a *App) requireAuth(next http.Handler) http.Handler {
	cfg := a.configSnapshot()
	if !cfg.LabPassword.valid() {
		return next
	}
	auth := newLabAuth(cfg.LabPassword)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			auth.handleLogin(w, r)
			return
		}
		if !auth.validSession(r, time.Now()) {
			if r.URL.Path == "/" {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in required"})
			return
		}
		if r.URL.Path == "/logout" {
			if requireMutation(w, r) {
				auth.setCookie(w, r, "", -1)
				w.WriteHeader(http.StatusNoContent)
			}
			return
		}
		// Handlers and the restreamer proxy never need the session.
		r.Header.Del("Cookie")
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
