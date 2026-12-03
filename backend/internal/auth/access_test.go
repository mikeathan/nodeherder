package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"node-herder/internal/auth"
)

func newAccessProvider(t *testing.T) (*auth.Provider, *auth.JWTService) {
	t.Helper()
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	cfg := auth.JWTConfig{Secret: []byte("access-test-secret-access-test-secret"), Expiration: time.Hour}
	return auth.NewProvider(cfg, "http://localhost/callback"), auth.NewJWTService(cfg)
}

func TestContextAccessPolicyFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name, mode, cidrs string
		want              auth.ContextAccessMode
		allowed, warnings int
	}{
		{name: "default is local", want: auth.ContextAccessLocal},
		{name: "token", mode: "token", want: auth.ContextAccessToken},
		{name: "public case-insensitive", mode: " Public ", want: auth.ContextAccessPublic},
		{name: "unknown falls back to local", mode: "open", want: auth.ContextAccessLocal, warnings: 1},
		{name: "allowed ranges", cidrs: "100.64.0.0/10", want: auth.ContextAccessLocal, allowed: 1},
		{name: "invalid ranges ignored", cidrs: "100.64.0.0/10,nope", want: auth.ContextAccessLocal, warnings: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MCP_ACCESS", tc.mode)
			t.Setenv("MCP_ALLOWED_CIDRS", tc.cidrs)
			policy, warnings := auth.ContextAccessPolicyFromEnv()
			if policy.Mode != tc.want || len(policy.Allowed) != tc.allowed || len(warnings) != tc.warnings {
				t.Fatalf("policy=%+v warnings=%v", policy, warnings)
			}
		})
	}
}

func TestContextAccessMatrix(t *testing.T) {
	provider, jwtService := newAccessProvider(t)
	valid, err := jwtService.GenerateJWT("llm-proxy", "Service")
	if err != nil {
		t.Fatal(err)
	}
	expired := auth.NewJWTService(auth.JWTConfig{Secret: []byte("access-test-secret-access-test-secret"), Expiration: -time.Hour})
	stale, err := expired.GenerateJWT("llm-proxy", "Service")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCP_ALLOWED_CIDRS", "100.64.0.0/10")
	vpn, _ := auth.ContextAccessPolicyFromEnv()

	local := auth.ContextAccessPolicy{Mode: auth.ContextAccessLocal}
	for _, tc := range []struct {
		name      string
		policy    auth.ContextAccessPolicy
		peer      string
		forwarded string
		token     string
		want      int
		identity  bool
	}{
		{name: "LAN without token", policy: local, peer: "192.168.1.20:5000", want: 200},
		{name: "loopback without token", policy: local, peer: "127.0.0.1:5000", want: 200},
		{name: "public without token", policy: local, peer: "203.0.113.9:5000", want: 401},
		{name: "public with service token", policy: local, peer: "203.0.113.9:5000", token: valid, want: 200, identity: true},
		{name: "public with expired token", policy: local, peer: "203.0.113.9:5000", token: stale, want: 401},
		{name: "LAN with expired token still admitted", policy: local, peer: "192.168.1.20:5000", token: stale, want: 200},
		{name: "LAN with valid token gets identity", policy: local, peer: "192.168.1.20:5000", token: valid, want: 200, identity: true},
		{name: "forged forwarded header from public peer", policy: local, peer: "203.0.113.9:5000", forwarded: "127.0.0.1", want: 401},
		{name: "token mode rejects LAN without token", policy: auth.ContextAccessPolicy{Mode: auth.ContextAccessToken}, peer: "192.168.1.20:5000", want: 401},
		{name: "token mode accepts token", policy: auth.ContextAccessPolicy{Mode: auth.ContextAccessToken}, peer: "192.168.1.20:5000", token: valid, want: 200, identity: true},
		{name: "public mode admits anyone", policy: auth.ContextAccessPolicy{Mode: auth.ContextAccessPublic}, peer: "203.0.113.9:5000", want: 200},
		{name: "allowed VPN range", policy: vpn, peer: "100.100.4.2:5000", want: 200},
		{name: "outside allowed VPN range", policy: vpn, peer: "100.200.4.2:5000", want: 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sawIdentity bool
			handler := provider.ContextAccess(tc.policy)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, sawIdentity = auth.GetUserFromContext(r)
				w.WriteHeader(http.StatusOK)
			}))
			r := httptest.NewRequest(http.MethodGet, "/api/context/devices", nil)
			r.RemoteAddr = tc.peer
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want || sawIdentity != tc.identity {
				t.Fatalf("status=%d identity=%v body=%s", w.Code, sawIdentity, w.Body.String())
			}
			if tc.want == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") == "" {
				t.Fatal("401 must advertise bearer authentication")
			}
		})
	}
}

func TestContextAccessRejectsRevokedToken(t *testing.T) {
	provider, jwtService := newAccessProvider(t)
	token, err := jwtService.GenerateJWT("user", "User")
	if err != nil {
		t.Fatal(err)
	}
	logout := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logout.AddCookie(&http.Cookie{Name: auth.CookieNameSession, Value: token})
	provider.OAuth().HandleLogout(httptest.NewRecorder(), logout)

	handler := provider.ContextAccess(auth.ContextAccessPolicy{Mode: auth.ContextAccessToken})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	r := httptest.NewRequest(http.MethodGet, "/api/mcp", nil)
	r.RemoteAddr = "203.0.113.9:5000"
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d", w.Code)
	}
}
