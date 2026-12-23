package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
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

func (a *App) requireAuth(next http.Handler) http.Handler {
	cfg := a.configSnapshot()
	if !cfg.hasWebAuth() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || !secureEqual(user, cfg.WebUser) || !secureEqual(password, cfg.WebPassword) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Camera Lab", charset="UTF-8"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secureEqual(a, b string) bool {
	left := sha256.Sum256([]byte(a))
	right := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(left[:], right[:]) == 1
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

func isLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
