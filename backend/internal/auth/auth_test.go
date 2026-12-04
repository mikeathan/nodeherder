package auth_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"node-herder/internal/auth"
	"os"
	"strings"
	"testing"
	"time"
)

// Test helpers
func setupTestProvider(t *testing.T, forceOfflineMode bool) *auth.Provider {
	t.Helper()
	setTestJWTSecret(t)

	// Set environment for testing
	// OFFLINE_STRICT_LOCAL=false disables local sign-in; true permits local clients
	// according to the direct-peer/trusted-proxy policy.
	if forceOfflineMode {
		os.Setenv("OFFLINE_STRICT_LOCAL", "false")
	} else {
		os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	}

	cfg := auth.WithDefaultJWTConfig()
	callbackURL := "http://localhost:8080/api/auth/callback"
	return auth.NewProvider(cfg, callbackURL)
}

func setTestJWTSecret(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "test-secret")
}

func assertCookie(t *testing.T, cookies []*http.Cookie, name string, shouldExist bool) *http.Cookie {
	t.Helper()
	for _, c := range cookies {
		if c.Name == name {
			if !shouldExist {
				t.Errorf("cookie %s should not exist", name)
			}
			return c
		}
	}
	if shouldExist {
		t.Errorf("expected cookie %s to exist", name)
	}
	return nil
}

func assertJSONResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int) map[string]interface{} {
	t.Helper()
	if w.Code != expectedStatus {
		t.Fatalf("expected status %d, got %d", expectedStatus, w.Code)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	return body
}

func TestGoogleOAuth_HandleLogin(t *testing.T) {
	// OFFLINE_STRICT_LOCAL=true + external IP = online (Google OAuth)
	// because: decide() returns IsLocalRequest() = false (use online)
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")

	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/login", nil)
	// Use external IP to trigger online mode when OFFLINE_STRICT_LOCAL=true
	req.RemoteAddr = "203.0.113.1:12345"

	oauth.HandleLogin(w, req)

	body := assertJSONResponse(t, w, http.StatusOK)

	// Should return OAuth URL
	url, ok := body["url"].(string)
	if !ok || url == "" {
		t.Fatalf("expected non-empty oauth url in response")
	}

	// URL should contain Google OAuth parameters
	if !strings.Contains(url, "accounts.google.com") {
		t.Errorf("expected Google OAuth URL, got: %s", url)
	}
	if !strings.Contains(url, "code_challenge") {
		t.Errorf("expected PKCE code_challenge in URL")
	}

	// Should set state cookie
	stateCookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameOAuthState, true)
	if stateCookie == nil {
		return
	}
	if !stateCookie.HttpOnly {
		t.Errorf("state cookie should be HttpOnly")
	}
	if stateCookie.Value == "" {
		t.Errorf("state cookie should have a value")
	}

	// Should set PKCE cookie
	pkceCookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameOAuthPKCE, true)
	if pkceCookie == nil {
		return
	}
	if !pkceCookie.HttpOnly {
		t.Errorf("PKCE cookie should be HttpOnly")
	}

	// PKCE cookie format: state.verifier
	parts := strings.Split(pkceCookie.Value, ".")
	if len(parts) < 2 {
		t.Errorf("expected PKCE cookie format 'state.verifier', got: %s", pkceCookie.Value)
	} else if parts[0] != stateCookie.Value {
		t.Errorf("PKCE state prefix should match state cookie, expected %s, got %s", stateCookie.Value, parts[0])
	}
}

func TestGoogleOAuth_HandleCallback_MissingParams(t *testing.T) {
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	tests := []struct {
		name  string
		url   string
		error string
	}{
		{"no params", "/api/auth/callback", "Missing code or state"},
		{"only code", "/api/auth/callback?code=abc", "Missing code or state"},
		{"only state", "/api/auth/callback?state=xyz", "Missing code or state"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			req.RemoteAddr = "203.0.113.1:12345" // External IP to force online when OFFLINE_STRICT_LOCAL=true

			oauth.HandleCallback(w, req)

			body := assertJSONResponse(t, w, http.StatusBadRequest)
			if errMsg, ok := body["error"].(string); !ok || !strings.Contains(errMsg, tt.error) {
				t.Errorf("expected error containing %q, got: %v", tt.error, body["error"])
			}
		})
	}
}

func TestGoogleOAuth_HandleCallback_InvalidState(t *testing.T) {
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/callback?code=abc&state=invalid", nil)
	req.RemoteAddr = "203.0.113.1:12345" // External IP to force online

	oauth.HandleCallback(w, req)

	body := assertJSONResponse(t, w, http.StatusBadRequest)
	if errMsg, ok := body["error"].(string); !ok || !strings.Contains(errMsg, "Invalid state") {
		t.Errorf("expected 'Invalid state' error, got: %v", body["error"])
	}
}

func TestGoogleOAuth_HandleLogout_NoToken(t *testing.T) {
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)

	oauth.HandleLogout(w, req)

	// Spec 075 AC-12: logout without a session is idempotent (204), not a server error.
	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Set-Cookie"), auth.CookieNameSession+"=;") {
		t.Errorf("expected stale session cookie to be cleared, got %q", w.Header().Get("Set-Cookie"))
	}
}

func TestServiceTokenHandlerLimitsFailedAttemptsPerClient(t *testing.T) {
	provider := setupTestProvider(t, false)
	t.Setenv("SERVICE_CLIENTS", "llm-proxy")
	t.Setenv("SERVICE_SECRET_llm_proxy", "right-secret")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	handler := provider.ServiceTokenHandler()
	request := func(peer, secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/token", strings.NewReader(`{"client_id":"llm-proxy","client_secret":"`+secret+`"}`))
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for i := 0; i < 5; i++ {
		if w := request("203.0.113.9:1000", "wrong"); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i, w.Code)
		}
	}
	blocked := request("203.0.113.9:1000", "right-secret")
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After after 5 failures, got %d %v", blocked.Code, blocked.Header())
	}
	if w := request("192.168.1.30:1000", "right-secret"); w.Code != http.StatusOK {
		t.Fatalf("another client must not be blocked, got %d", w.Code)
	}
	for i := 0; i < 10; i++ {
		if w := request("192.168.1.30:1000", "right-secret"); w.Code != http.StatusOK {
			t.Fatalf("successful requests must never be limited, got %d", w.Code)
		}
	}
}

func TestGoogleOAuth_HandleLogout_WithValidToken(t *testing.T) {
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	// Create a valid JWT
	cfg := auth.WithDefaultJWTConfig()
	jwtService := auth.NewJWTService(cfg)
	token, err := jwtService.GenerateJWT("test-user-id", "Test User")
	if err != nil {
		t.Fatalf("failed to generate JWT: %v", err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieNameSession, Value: token})

	oauth.HandleLogout(w, req)

	body := assertJSONResponse(t, w, http.StatusOK)
	if status, ok := body["status"].(string); !ok || status != "success" {
		t.Errorf("expected status 'success', got: %v", body["status"])
	}

	// Session cookie should be cleared
	sessionCookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameSession, true)
	if sessionCookie != nil && sessionCookie.MaxAge != -1 {
		t.Errorf("expected session cookie to be cleared (MaxAge=-1)")
	}
}

func TestGoogleOAuth_HandleMe_Unauthorized(t *testing.T) {
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/me", nil)

	oauth.HandleMe(w, req)

	body := assertJSONResponse(t, w, http.StatusUnauthorized)
	if errMsg, ok := body["error"].(string); !ok || errMsg != "unauthorized" {
		t.Errorf("expected 'unauthorized' error, got: %v", body["error"])
	}
}

func TestServiceTokenHandler(t *testing.T) {
	setTestJWTSecret(t)
	t.Setenv("SERVICE_CLIENTS", "service-client")
	t.Setenv("SERVICE_SECRET_service_client", "service-secret")

	cfg := auth.WithDefaultJWTConfig()
	provider := auth.NewProvider(cfg, "http://localhost:8080/api/auth/callback")
	handler := provider.ServiceTokenHandler()

	testCases := []struct {
		name        string
		body        string
		status      int
		errContains string
	}{
		{
			name:        "invalid json",
			body:        "{",
			status:      http.StatusBadRequest,
			errContains: "invalid request",
		},
		{
			name:        "invalid credentials",
			body:        `{"client_id":"service-client","client_secret":"wrong"}`,
			status:      http.StatusUnauthorized,
			errContains: "invalid credentials",
		},
		{
			name:   "valid credentials",
			body:   `{"client_id":"service-client","client_secret":"service-secret"}`,
			status: http.StatusOK,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/api/auth/token", strings.NewReader(testCase.body))

			handler.ServeHTTP(w, req)

			if testCase.status != http.StatusOK {
				body := assertJSONResponse(t, w, testCase.status)
				if errMsg, ok := body["error"].(string); !ok || !strings.Contains(errMsg, testCase.errContains) {
					t.Errorf("expected error containing %q, got: %v", testCase.errContains, body["error"])
				}
				return
			}

			if w.Code != http.StatusOK {
				t.Fatalf("expected status %d, got %d", http.StatusOK, w.Code)
			}

			var resp struct {
				AccessToken string `json:"access_token"`
				ExpiresIn   int64  `json:"expires_in"`
			}

			if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
				t.Fatalf("failed to decode response: %v", err)
			}

			if resp.AccessToken == "" {
				t.Fatal("expected access_token to be set")
			}
			if resp.ExpiresIn != int64(cfg.Expiration.Seconds()) {
				t.Errorf("expected expires_in %d, got %d", int64(cfg.Expiration.Seconds()), resp.ExpiresIn)
			}

			jwtService := auth.NewJWTService(cfg)
			claims, err := jwtService.ValidateJWT(resp.AccessToken)
			if err != nil {
				t.Fatalf("failed to validate service token: %v", err)
			}
			if claims.UserID != "service-client" {
				t.Errorf("expected UserID service-client, got %s", claims.UserID)
			}
			if claims.Username != "Service" {
				t.Errorf("expected Username Service, got %s", claims.Username)
			}
		})
	}
}

func TestOfflineOAuth_HandleLogin(t *testing.T) {
	// OFFLINE_STRICT_LOCAL=true + local IP = offline
	// because: decide() returns IsLocalRequest() = true (use offline)
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:12345" // Local IP to trigger offline

	oauth.HandleLogin(w, req)

	body := assertJSONResponse(t, w, http.StatusOK)

	// Should return offline start URL
	url, ok := body["url"].(string)
	if !ok || url == "" {
		t.Fatalf("expected non-empty url in response")
	}

	if !strings.Contains(url, "/offline/start") {
		t.Errorf("expected offline start URL, got: %s", url)
	}

	// Should NOT set OAuth state/PKCE cookies (offline flow doesn't need them)
	assertCookie(t, w.Result().Cookies(), auth.CookieNameOAuthState, false)
	assertCookie(t, w.Result().Cookies(), auth.CookieNameOAuthPKCE, false)
}

func TestOfflineOAuth_HandleCallback_NotSupported(t *testing.T) {
	// OFFLINE_STRICT_LOCAL=true + local IP = offline (callback not supported)
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/callback?code=abc&state=xyz", nil)
	req.RemoteAddr = "127.0.0.1:12345" // Local IP for offline

	oauth.HandleCallback(w, req)

	body := assertJSONResponse(t, w, http.StatusNotImplemented)
	if errMsg, ok := body["error"].(string); !ok || !strings.Contains(errMsg, "not supported") {
		t.Errorf("expected 'not supported' error, got: %v", body["error"])
	}
}

func TestOfflineOAuth_HandleOfflineStart(t *testing.T) {
	setTestJWTSecret(t)
	// Need to set environment variables for redirect
	os.Setenv("APP_ENV", "development")
	os.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")

	cfg := auth.WithDefaultJWTConfig()
	callbackURL := "http://localhost:8080/api/auth/callback"
	provider := auth.NewProvider(cfg, callbackURL)

	// Access the delegator and call HandleOfflineStart directly
	type offlineStarter interface {
		HandleOfflineStart(http.ResponseWriter, *http.Request)
	}

	delegator, ok := provider.OAuth().(offlineStarter)
	if !ok {
		t.Fatal("provider.OAuth() should support HandleOfflineStart")
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/offline/start", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	delegator.HandleOfflineStart(w, req)

	// Should redirect to frontend (like online callback does)
	if w.Code != http.StatusFound {
		t.Fatalf("expected status 302 (redirect), got %d. Response: %s", w.Code, w.Body.String())
	}

	// Should set session cookie with JWT
	sessionCookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameSession, true)
	if sessionCookie == nil {
		return
	}
	if sessionCookie.Value == "" {
		t.Errorf("session cookie should have a JWT token")
	}

	// Should redirect to frontend URL
	location := w.Header().Get("Location")
	if !strings.Contains(location, "localhost:4100") {
		t.Errorf("expected redirect to frontend, got: %s", location)
	}
}

func TestOfflineOAuth_HandleLogout(t *testing.T) {
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")
	provider := setupTestProvider(t, false)
	oauth := provider.OAuth()

	// Create a valid JWT for offline user
	cfg := auth.WithDefaultJWTConfig()
	jwtService := auth.NewJWTService(cfg)
	token, err := jwtService.GenerateJWT("local", "Offline User")
	if err != nil {
		t.Fatalf("failed to generate JWT: %v", err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.RemoteAddr = "127.0.0.1:12345" // Local IP for offline
	req.AddCookie(&http.Cookie{Name: auth.CookieNameSession, Value: token})

	oauth.HandleLogout(w, req)

	body := assertJSONResponse(t, w, http.StatusOK)
	if status, ok := body["status"].(string); !ok || status != "success" {
		t.Errorf("expected status 'success', got: %v", body["status"])
	}
}

func TestAuthDelegator_PicksCorrectImplementation(t *testing.T) {
	setTestJWTSecret(t)
	os.Setenv("OFFLINE_STRICT_LOCAL", "true")

	cfg := auth.WithDefaultJWTConfig()
	callbackURL := "http://localhost:8080/api/auth/callback"
	provider := auth.NewProvider(cfg, callbackURL)
	oauth := provider.OAuth()

	tests := []struct {
		name          string
		remoteAddr    string
		expectOffline bool
	}{
		{"localhost IP should use offline", "127.0.0.1:12345", true},
		{"loopback IPv6 should use offline", "[::1]:12345", true},
		{"external host should use online", "203.0.113.1:12345", false},
		{"external IPv6 should use online", "[2001:db8::1]:12345", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/api/auth/login", nil)
			req.RemoteAddr = tt.remoteAddr

			oauth.HandleLogin(w, req)

			body := assertJSONResponse(t, w, http.StatusOK)
			url, _ := body["url"].(string)

			isOffline := strings.Contains(url, "/offline/start")
			if isOffline != tt.expectOffline {
				t.Errorf("expected offline=%v, got offline=%v (url: %s)", tt.expectOffline, isOffline, url)
			}
		})
	}
}

func TestAuthDelegator_RegisterRoutes(t *testing.T) {
	setTestJWTSecret(t)
	cfg := auth.WithDefaultJWTConfig()
	callbackURL := "http://localhost:8080/api/auth/callback"
	provider := auth.NewProvider(cfg, callbackURL)

	// Mock registrar to track registered routes
	registered := []routeInfo{}

	mockRegistrar := &mockRouteRegistrar{
		routes: &registered,
	}

	provider.OAuth().RegisterRoutes(mockRegistrar)

	expectedRoutes := []routeInfo{
		{"GET", "/api/auth/mode", true},
		{"POST", "/api/auth/login", true},
		{"POST", "/api/auth/logout", true},
		{"GET", "/api/auth/callback", true},
		{"GET", "/api/auth/offline/start", true},
		{"POST", "/api/auth/offline/start", true},
		{"GET", "/api/auth/me", false},
	}

	if len(registered) != len(expectedRoutes) {
		t.Fatalf("expected %d routes, got %d", len(expectedRoutes), len(registered))
	}

	for i, expected := range expectedRoutes {
		if registered[i].method != expected.method ||
			registered[i].path != expected.path ||
			registered[i].public != expected.public {
			t.Errorf("route %d: expected %+v, got %+v", i, expected, registered[i])
		}
	}
}

// Mock route registrar for testing
type routeInfo struct {
	method string
	path   string
	public bool
}

type mockRouteRegistrar struct {
	routes *[]routeInfo
}

func (m *mockRouteRegistrar) GET(path string, handler http.Handler) {
	*m.routes = append(*m.routes, routeInfo{"GET", path, false})
}

func (m *mockRouteRegistrar) POST(path string, handler http.Handler) {
	*m.routes = append(*m.routes, routeInfo{"POST", path, false})
}

func (m *mockRouteRegistrar) PublicGET(path string, handler http.Handler) {
	*m.routes = append(*m.routes, routeInfo{"GET", path, true})
}

func (m *mockRouteRegistrar) PublicPOST(path string, handler http.Handler) {
	*m.routes = append(*m.routes, routeInfo{"POST", path, true})
}

func TestSessionCookieMatchesTokenExpiry(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
	for _, duration := range []time.Duration{24 * time.Hour, 2 * time.Hour} {
		t.Run(duration.String(), func(t *testing.T) {
			jwt := auth.NewJWTService(auth.JWTConfig{Secret: []byte("test-secret"), Expiration: duration})
			offline := auth.NewOfflineOAuth(jwt, auth.NewTokenBlacklist(), "")
			w := httptest.NewRecorder()
			offline.(auth.OfflineAuth).HandleOfflineStart(w, httptest.NewRequest("GET", "/api/auth/offline/start", nil))
			cookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameSession, true)
			if cookie == nil {
				t.Fatal("missing session cookie")
			}
			claims, err := jwt.ValidateJWT(cookie.Value)
			if err != nil {
				t.Fatal(err)
			}
			if cookie.MaxAge < int(duration.Seconds())-1 || cookie.MaxAge > int(duration.Seconds()) {
				t.Fatalf("cookie MaxAge=%d, want approximately %v", cookie.MaxAge, duration)
			}
			if !cookie.Expires.Equal(claims.ExpiresAt.Time) || !cookie.HttpOnly || cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatalf("cookie persistence or flags do not match the session")
			}
		})
	}
}

func TestAuthModeAndLocalStartUseSamePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, enabled, address, mode string
		startStatus                  int
	}{
		{"local enabled", "true", "192.168.1.2:1234", "local", 302},
		{"external", "true", "203.0.113.1:1234", "google", 403},
		{"disabled", "false", "192.168.1.2:1234", "google", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET_KEY", "test-secret")
			t.Setenv("OFFLINE_STRICT_LOCAL", tc.enabled)
			t.Setenv("APP_ENV", "development")
			t.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
			p := auth.NewProvider(auth.WithDefaultJWTConfig(), "")
			modeProvider, ok := p.OAuth().(interface {
				HandleMode(http.ResponseWriter, *http.Request)
			})
			if !ok {
				t.Fatal("missing mode handler")
			}
			request := httptest.NewRequest("GET", "/api/auth/mode", nil)
			request.RemoteAddr = tc.address
			w := httptest.NewRecorder()
			modeProvider.HandleMode(w, request)
			var body struct {
				Mode auth.AuthMode `json:"mode"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || string(body.Mode) != tc.mode || w.Header().Get("Cache-Control") != "no-store" || len(w.Result().Cookies()) != 0 {
				t.Fatalf("unexpected mode response: %d %s", w.Code, w.Body.String())
			}
			w = httptest.NewRecorder()
			p.OAuth().(auth.OfflineAuth).HandleOfflineStart(w, request)
			if w.Code != tc.startStatus {
				t.Fatalf("local start=%d, want %d", w.Code, tc.startStatus)
			}
			if tc.startStatus == 403 && len(w.Result().Cookies()) != 0 {
				t.Fatal("denied request issued cookie")
			}
		})
	}
}

func localSignInProvider(t *testing.T, cidrs, pin string) (*auth.Provider, func(*http.Request) map[string]any) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "test-secret")
	t.Setenv("OFFLINE_STRICT_LOCAL", "true")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	t.Setenv("APP_ENV", "development")
	t.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
	t.Setenv("LOCAL_SIGNIN_CIDRS", cidrs)
	t.Setenv("LOCAL_SIGNIN_PIN", pin)
	p := auth.NewProvider(auth.WithDefaultJWTConfig(), "")
	mode := func(r *http.Request) map[string]any {
		w := httptest.NewRecorder()
		p.OAuth().(interface {
			HandleMode(http.ResponseWriter, *http.Request)
		}).HandleMode(w, r)
		return assertJSONResponse(t, w, http.StatusOK)
	}
	return p, mode
}

// Spec 075 AC-13: LOCAL_SIGNIN_CIDRS narrows local sign-in; unset keeps every local client.
func TestLocalSignInCIDRsNarrowLocalClients(t *testing.T) {
	for _, tc := range []struct {
		name, cidrs, peer string
		local             bool
	}{
		{"unset keeps LAN", "", "192.168.1.2:1234", true},
		{"inside range", "192.168.1.0/24", "192.168.1.2:1234", true},
		{"single address", "192.168.1.2", "192.168.1.2:1234", true},
		{"other LAN range", "192.168.1.0/24", "10.0.0.5:1234", false},
		{"public never local", "0.0.0.0/0", "203.0.113.1:1234", false},
		{"invalid list denies", "192.168.1.0/99", "192.168.1.2:1234", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, mode := localSignInProvider(t, tc.cidrs, "")
			r := httptest.NewRequest(http.MethodGet, "/api/auth/offline/start", nil)
			r.RemoteAddr = tc.peer
			want := "google"
			if tc.local {
				want = "local"
			}
			if body := mode(r); body["mode"] != want {
				t.Fatalf("mode=%v, want %s", body["mode"], want)
			}
			w := httptest.NewRecorder()
			p.OAuth().(auth.OfflineAuth).HandleOfflineStart(w, r)
			if tc.local != (w.Code == http.StatusFound) || (!tc.local && len(w.Result().Cookies()) != 0) {
				t.Fatalf("start status=%d cookies=%d, local=%v", w.Code, len(w.Result().Cookies()), tc.local)
			}
		})
	}
}

// Spec 075 AC-14: LOCAL_SIGNIN_PIN requires a posted PIN, refuses GET and limits failures.
func TestLocalSignInPIN(t *testing.T) {
	p, mode := localSignInProvider(t, "", "2468")
	start := func(method, pin, peer string) *httptest.ResponseRecorder {
		var r *http.Request
		if method == http.MethodPost {
			r = httptest.NewRequest(method, "/api/auth/offline/start", strings.NewReader(url.Values{"pin": {pin}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(method, "/api/auth/offline/start", nil)
		}
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		p.OAuth().(auth.OfflineAuth).HandleOfflineStart(w, r)
		return w
	}
	modeRequest := httptest.NewRequest(http.MethodGet, "/api/auth/mode", nil)
	modeRequest.RemoteAddr = "192.168.1.2:1234"
	if body := mode(modeRequest); body["mode"] != "local" || body["pinRequired"] != true {
		t.Fatalf("mode response %v lacks pinRequired", body)
	}
	if w := start(http.MethodGet, "", "192.168.1.2:1234"); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Fatalf("GET with a PIN configured: status=%d", w.Code)
	}
	w := start(http.MethodPost, "0000", "192.168.1.2:1234")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "http://localhost:4100/?auth=pin-invalid" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("wrong PIN: status=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	w = start(http.MethodPost, "2468", "192.168.1.2:1234")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "http://localhost:4100/?auth=success" || len(w.Result().Cookies()) != 1 {
		t.Fatalf("right PIN: status=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	for i := 0; i < 5; i++ {
		start(http.MethodPost, "1111", "192.168.1.3:1234")
	}
	w = start(http.MethodPost, "2468", "192.168.1.3:1234")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "http://localhost:4100/?auth=pin-locked" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("locked client: status=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	if w = start(http.MethodPost, "2468", "192.168.1.2:1234"); w.Code != http.StatusFound {
		t.Fatalf("another client must not share the lock: status=%d", w.Code)
	}
}

// Without LOCAL_SIGNIN_PIN the mode response is unchanged (no pinRequired field).
func TestLocalSignInWithoutPINKeepsModeResponse(t *testing.T) {
	_, mode := localSignInProvider(t, "", "")
	r := httptest.NewRequest(http.MethodGet, "/api/auth/mode", nil)
	r.RemoteAddr = "192.168.1.2:1234"
	if body := mode(r); len(body) != 1 || body["mode"] != "local" {
		t.Fatalf("mode response changed without a PIN: %v", body)
	}
}

func TestProxyTrustControlsModeAndLocalSession(t *testing.T) {
	for _, tc := range []struct {
		name, peer, trusted, clientIP, forwarded string
		local                                    bool
	}{
		{"direct attacker", "203.0.113.10:1234", "", "127.0.0.1", "127.0.0.1", false},
		{"unconfigured Nginx", "172.19.0.2:1234", "", "192.168.1.2", "192.168.1.2", false},
		{"configured Nginx local", "172.19.0.2:1234", "172.19.0.2/32", "192.168.1.2", "192.168.1.2", true},
		{"configured Nginx public with forged chain", "172.19.0.2:1234", "172.19.0.2/32", "203.0.113.10", "127.0.0.1, 203.0.113.10", false},
		{"configured Nginx missing client", "172.19.0.2:1234", "172.19.0.2/32", "", "", false},
		{"direct LAN remains local", "192.168.1.2:1234", "172.19.0.2/32", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET_KEY", "test-secret")
			t.Setenv("OFFLINE_STRICT_LOCAL", "true")
			t.Setenv("TRUSTED_PROXY_CIDRS", tc.trusted)
			t.Setenv("APP_ENV", "development")
			t.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
			p := auth.NewProvider(auth.WithDefaultJWTConfig(), "")
			r := httptest.NewRequest(http.MethodGet, "/api/auth/mode", nil)
			r.RemoteAddr = tc.peer
			if tc.clientIP != "" {
				r.Header.Set("X-Real-IP", tc.clientIP)
			}
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			w := httptest.NewRecorder()
			p.OAuth().(interface {
				HandleMode(http.ResponseWriter, *http.Request)
			}).HandleMode(w, r)
			mode := "google"
			if tc.local {
				mode = "local"
			}
			if body := assertJSONResponse(t, w, http.StatusOK); body["mode"] != mode {
				t.Fatalf("mode=%v, want %s", body["mode"], mode)
			}
			w = httptest.NewRecorder()
			p.OAuth().(auth.OfflineAuth).HandleOfflineStart(w, r)
			if !tc.local {
				if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
					t.Fatalf("untrusted request issued local session: status=%d", w.Code)
				}
				return
			}
			if w.Code != http.StatusFound {
				t.Fatalf("trusted local start=%d, want redirect", w.Code)
			}
			cookie := assertCookie(t, w.Result().Cookies(), auth.CookieNameSession, true)
			if cookie == nil {
				return
			}
			if _, err := auth.NewJWTService(auth.WithDefaultJWTConfig()).ValidateJWT(cookie.Value); err != nil {
				t.Fatalf("local session is not usable: %v", err)
			}
		})
	}
}

func TestCookiePolicySupportsTLSAndExplicitTermination(t *testing.T) {
	for _, tc := range []struct {
		name, url, override string
		secure              bool
	}{
		{"local HTTP", "http://localhost", "", false},
		{"direct HTTPS", "https://localhost", "", true},
		{"TLS terminator", "http://localhost", "true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET_KEY", "test-secret")
			t.Setenv("AUTH_COOKIE_SECURE", tc.override)
			t.Setenv("APP_ENV", "development")
			t.Setenv("FRONTEND_BASE_URL", "http://localhost:4100")
			provider := auth.NewProvider(auth.WithDefaultJWTConfig(), "")
			request := httptest.NewRequest("POST", tc.url+"/api/auth/login", nil)
			response := httptest.NewRecorder()
			provider.OAuth().HandleLogin(response, request)
			for _, cookie := range response.Result().Cookies() {
				if cookie.Secure != tc.secure || !cookie.HttpOnly {
					t.Fatalf("OAuth cookie %s flags: %+v", cookie.Name, cookie)
				}
			}
			offline := auth.NewOfflineOAuth(auth.NewJWTService(auth.WithDefaultJWTConfig()), auth.NewTokenBlacklist(), "").(auth.OfflineAuth)
			request.Header.Set("X-Forwarded-Proto", "https")
			response = httptest.NewRecorder()
			offline.HandleLogin(response, request)
			scheme := "http"
			if tc.secure {
				scheme = "https"
			}
			if body := assertJSONResponse(t, response, http.StatusOK); body["url"] != scheme+"://localhost/api/auth/offline/start" {
				t.Fatalf("local sign-in URL ignores public HTTPS policy: %v", body["url"])
			}
			response = httptest.NewRecorder()
			offline.HandleOfflineStart(response, request)
			cookie := assertCookie(t, response.Result().Cookies(), auth.CookieNameSession, true)
			if cookie.Secure != tc.secure || !cookie.HttpOnly {
				t.Fatalf("session flags: %+v", cookie)
			}
			request.AddCookie(cookie)
			response = httptest.NewRecorder()
			offline.HandleLogout(response, request)
			expired := assertCookie(t, response.Result().Cookies(), auth.CookieNameSession, true)
			if expired.MaxAge >= 0 || expired.Secure != tc.secure {
				t.Fatalf("logout cookie: %+v", expired)
			}
		})
	}
}
