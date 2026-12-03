package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"node-herder/internal/ratelimiter"
	"node-herder/utils"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// Cookie names used in the OAuth + session flow.
// - CookieNameOAuthState: short-lived anti-CSRF state used during OAuth redirect
// - CookieNameOAuthPKCE: short-lived PKCE code_verifier (bound to state)
// - CookieNameSession: persisted session/JWT after successful auth
const CookieNameOAuthState = "oauthstate"
const CookieNameSession = "session"
const CookieNameOAuthPKCE = "oauthpkce"

// Provider owns session issuing, validation and revocation for the HTTP API.
type Provider struct {
	jwt       *JWTService
	oauth     AuthProvider
	blacklist *TokenBlacklist
	// tokenFailures throttles failed /api/auth/token attempts per client address.
	tokenFailures *ratelimiter.FailureLimiter
}

// ProviderOption configures optional Provider behaviour.
type ProviderOption func(*providerOptions)

type providerOptions struct {
	revocationPath string
}

// WithRevocationStore persists revoked sessions to path so logouts survive restarts.
// Without it revocations are memory-only (tests and tools).
func WithRevocationStore(path string) ProviderOption {
	return func(o *providerOptions) { o.revocationPath = path }
}

// Failed service-token attempts allowed per client address per window before 429.
const (
	serviceTokenMaxFailures = 5
	serviceTokenFailWindow  = time.Minute
)

// NewProvider builds the hybrid Google/local sign-in provider.
func NewProvider(cfg JWTConfig, oauthCallbackURL string, opts ...ProviderOption) *Provider {
	options := providerOptions{}
	for _, opt := range opts {
		opt(&options)
	}
	j := NewJWTService(cfg)
	b := NewTokenBlacklist()
	if options.revocationPath != "" {
		b = NewPersistentTokenBlacklist(options.revocationPath)
	}
	// Service-token and local sign-in PIN failures share one per-client limiter.
	failures := ratelimiter.NewFailureLimiter(serviceTokenMaxFailures, serviceTokenFailWindow)
	online := NewGoogleOAuth(j, b, oauthCallbackURL)
	pin := strings.TrimSpace(os.Getenv("LOCAL_SIGNIN_PIN"))
	offline := &offlineOAuth{jwtService: j, blacklist: b, basePath: "/api/auth", RedirectURL: oauthCallbackURL, pin: pin, failures: failures}

	decide := localSignInDecider(os.Getenv("LOCAL_SIGNIN_CIDRS"))
	o := newAuthDelegator(online, offline, decide)
	o.pinRequired = pin != ""

	utils.LogInfof("Auth hybrid enabled (default offline=%v, local sign-in PIN=%v)", utils.GetAuthLocalOfflineMode(), pin != "")
	return &Provider{jwt: j, oauth: o, blacklist: b, tokenFailures: failures}
}

// localSignInDecider reports whether a request may use local sign-in: OFFLINE_STRICT_LOCAL is
// on, the client is local (IsLocalRequest) and, when LOCAL_SIGNIN_CIDRS is set, the client is
// inside one of its ranges. An invalid list offers local sign-in to no one (Google remains), as
// reported at startup by utils.NetworkConfigWarnings (spec 075 AC-13).
func localSignInDecider(rawCIDRs string) func(*http.Request) bool {
	allowed, err := utils.ParsePrefixList(rawCIDRs)
	invalid := err != nil
	return func(r *http.Request) bool {
		if !utils.GetAuthLocalOfflineMode() || invalid || !utils.IsLocalRequest(r) {
			return false
		}
		if len(allowed) == 0 {
			return true
		}
		ip, ok := utils.ResolveClientIP(r)
		return ok && utils.PrefixesContain(allowed, ip)
	}
}

func (m *Provider) Middleware() func(http.Handler) http.Handler {
	return Auth(m.jwt, m.blacklist)
}

func (m *Provider) OAuth() AuthProvider {
	return m.oauth
}

type RouteRegistrar interface {
	GET(path string, handler http.Handler)
	POST(path string, handler http.Handler)
	PublicGET(path string, handler http.Handler)
	PublicPOST(path string, handler http.Handler)
}

type OAuth interface {
	HandleLogin(http.ResponseWriter, *http.Request)
	HandleCallback(http.ResponseWriter, *http.Request)
	HandleLogout(http.ResponseWriter, *http.Request)
	HandleMe(http.ResponseWriter, *http.Request)
}

// AuthProvider is the top-level interface for route registration
type AuthProvider interface {
	OAuth
	RegisterRoutes(registrar RouteRegistrar)
}

// Optional interface for offline-specific routes
type OfflineAuth interface {
	OAuth
	HandleOfflineStart(http.ResponseWriter, *http.Request)
}

// Offline Local OAuth implementation
type offlineOAuth struct {
	jwtService  *JWTService
	blacklist   *TokenBlacklist
	basePath    string
	RedirectURL string
	// pin, when set (LOCAL_SIGNIN_PIN), must be posted to start a local session.
	pin      string
	failures *ratelimiter.FailureLimiter
}

// maxPINFormBytes bounds the local sign-in form body.
const maxPINFormBytes = 1 << 10

// Values of the frontend ?auth= parameter after a refused local sign-in.
const (
	authResultPINInvalid = "pin-invalid"
	authResultPINLocked  = "pin-locked"
)

func NewOfflineOAuth(jwtService *JWTService, blacklist *TokenBlacklist, callbackURL string) OAuth {
	return &offlineOAuth{
		jwtService:  jwtService,
		blacklist:   blacklist,
		basePath:    "/api/auth",
		RedirectURL: callbackURL,
	}
}

func (o *offlineOAuth) HandleLogin(w http.ResponseWriter, r *http.Request) {
	// Build URL using the request's host instead of RedirectURL
	// This ensures we get the correct base URL for offline/start
	scheme := "http"
	if secureCookies(r) {
		scheme = "https"
	}
	url := fmt.Sprintf("%s://%s%s/offline/start", scheme, r.Host, o.basePath)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": url})
}

func (o *offlineOAuth) HandleCallback(w http.ResponseWriter, r *http.Request) {
	// Callback not used in offline flow - frontend opens /offline/start directly
	writeJSONAuthError(w, http.StatusNotImplemented, "callback not supported in offline mode")
}

// HandleOfflineStart creates the shared local session. Without a PIN it accepts GET (the
// original flow) and POST. With LOCAL_SIGNIN_PIN set only a form POST carrying the matching
// "pin" field succeeds; wrong PINs count towards the per-client failure limit, and the browser
// is sent back to the login page with ?auth=pin-invalid or ?auth=pin-locked (spec 075 AC-14).
func (o *offlineOAuth) HandleOfflineStart(w http.ResponseWriter, r *http.Request) {
	if o.pin != "" && !o.checkPIN(w, r) {
		return
	}
	// Create a local session for an offline user
	token, expiresAt, err := o.jwtService.generateJWT("local", "Offline User")
	if err != nil {
		writeJSONAuthError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	setSessionCookie(w, r, token, expiresAt)

	// Build the frontend success redirect URL from environment.
	frontendURL, err := frontendAuthSuccessURL()
	if err != nil {
		writeJSONAuthError(w, http.StatusInternalServerError, "Failed to get URL for redirect: "+err.Error())
		return
	}

	// Redirect back to frontend, just like online OAuth flow
	http.Redirect(w, r, frontendURL, http.StatusFound)
}

// checkPIN verifies the posted PIN, answering the request itself when it is refused.
func (o *offlineOAuth) checkPIN(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeJSONAuthError(w, http.StatusForbidden, "local sign-in requires the PIN")
		return false
	}
	client := utils.ClientKey(r)
	if blocked, _ := o.failures.Blocked(client); blocked {
		redirectAuthResult(w, r, authResultPINLocked)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPINFormBytes)
	if err := r.ParseForm(); err != nil {
		writeJSONAuthError(w, http.StatusBadRequest, "invalid sign-in form")
		return false
	}
	posted := sha256.Sum256([]byte(r.PostFormValue("pin")))
	want := sha256.Sum256([]byte(o.pin))
	if subtle.ConstantTimeCompare(posted[:], want[:]) != 1 {
		o.failures.Fail(client)
		utils.LogWarnf("Local sign-in PIN rejected for %s", client)
		redirectAuthResult(w, r, authResultPINInvalid)
		return false
	}
	return true
}

// redirectAuthResult sends the browser back to the login page with ?auth=<result>.
func redirectAuthResult(w http.ResponseWriter, r *http.Request, result string) {
	base, err := utils.GetFrontendBaseURL()
	if err != nil {
		writeJSONAuthError(w, http.StatusForbidden, "local sign-in was refused")
		return
	}
	http.Redirect(w, r, base+"/?auth="+result, http.StatusSeeOther)
}

func (o *offlineOAuth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	LogoutHandler(o.jwtService, o.blacklist)(w, r)
}

func (o *offlineOAuth) HandleMe(w http.ResponseWriter, r *http.Request) {
	MeHandler()(w, r)
}

// Google OAuth implementation
type googleOAuth struct {
	config     *oauth2.Config
	jwtService *JWTService
	blacklist  *TokenBlacklist
	basePath   string
	client     *http.Client
}

func NewGoogleOAuth(jwtService *JWTService, blacklist *TokenBlacklist, callbackURL string) OAuth {
	config := &oauth2.Config{
		RedirectURL:  callbackURL,
		ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		Scopes: []string{
			"https://www.googleapis.com/auth/userinfo.email",
			"https://www.googleapis.com/auth/userinfo.profile",
		},
		Endpoint: google.Endpoint,
	}
	return &googleOAuth{
		config:     config,
		jwtService: jwtService,
		blacklist:  blacklist,
		basePath:   "/api/auth",
		client:     &http.Client{Timeout: 15 * time.Second},
	}
}

func (o *googleOAuth) HandleLogin(w http.ResponseWriter, r *http.Request) {

	state := generateState()
	// Store an anti-CSRF state value. Google will return this value and we verify it in the callback.
	// SameSite=Lax allows redirect back across ports on the same host and protects against CSRF on top-level nav.
	setStateCookie(w, r, state)

	// PKCE: generate verifier and challenge
	verifier := generatePKCEVerifier(64)
	challenge := generatePKCEChallenge(verifier)

	// Store the PKCE code_verifier in an HttpOnly cookie, bound to the state (format: state.verifier).
	setPKCECookie(w, r, state, verifier)

	url := o.config.AuthCodeURL(
		state,
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": url})

}

func (o *googleOAuth) HandleCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")

	if code == "" || state == "" {
		writeJSONAuthError(w, http.StatusBadRequest, "Missing code or state")
		return
	}

	// Verify the anti-CSRF state value matches what we stored during login.
	if err := validateStateCookie(r, state); err != nil {
		writeJSONAuthError(w, http.StatusBadRequest, "Invalid state")
		return
	}

	// Retrieve and validate the PKCE verifier from the cookie, ensuring it's bound to the same state.
	verifier, err := extractPKCEVerifierFromCookie(r, state)
	if err != nil {
		writeJSONAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, o.client)
	token, err := o.config.Exchange(
		ctx,
		code,
		oauth2.SetAuthURLParam("code_verifier", verifier),
	)
	if err != nil {
		writeJSONAuthError(w, http.StatusBadRequest, "Failed to exchange token")
		return
	}

	if token.AccessToken == "" {
		writeJSONAuthError(w, http.StatusBadRequest, "Empty access token received from Google")
		return
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v2/userinfo", nil)
	if err != nil {
		writeJSONAuthError(w, http.StatusBadGateway, "Failed to prepare user info request")
		return
	}
	request.Header.Set("Authorization", "Bearer "+token.AccessToken)
	resp, err := o.client.Do(request)
	if err != nil {
		writeJSONAuthError(w, http.StatusBadRequest, "Failed to get user info")
		return
	}
	defer resp.Body.Close()

	var user map[string]any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&user) != nil {
		writeJSONAuthError(w, http.StatusBadGateway, "Invalid user info response")
		return
	}

	userID, okID := user["id"].(string)
	userName, okName := user["name"].(string)
	if !okID || !okName {
		writeJSONAuthError(w, http.StatusInternalServerError, "Invalid user info from Google")
		return
	}

	// create JWT
	jwt, expiresAt, err := o.jwtService.generateJWT(userID, userName)
	if err != nil {
		writeJSONAuthError(w, http.StatusInternalServerError, "Failed to create JWT: "+err.Error())
		return
	}

	// Persist the authenticated session (JWT) as an HttpOnly cookie; SameSite=Lax works with top-level redirects.
	setSessionCookie(w, r, jwt, expiresAt)

	// Build the frontend success redirect URL from environment.
	frontendURL, err := frontendAuthSuccessURL()
	if err != nil {
		writeJSONAuthError(w, http.StatusInternalServerError, "Failed to get URL for redirect: "+err.Error())
		return
	}

	// Clear the short-lived state and PKCE cookies; they're no longer needed after successful exchange.
	clearCookie(w, r, CookieNameOAuthPKCE)
	clearCookie(w, r, CookieNameOAuthState)

	// Always redirect back to frontend for full-page OAuth flow.
	http.Redirect(w, r, frontendURL, http.StatusFound)
}

func (o *googleOAuth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	LogoutHandler(o.jwtService, o.blacklist)(w, r)
}

func (o *googleOAuth) HandleMe(w http.ResponseWriter, r *http.Request) {
	MeHandler()(w, r)
}

// authDelegator
// Delegator that routes to online or offline auth
// based on a simple predicate. If decider returns true, offline is used;
// otherwise online is used.
type authDelegator struct {
	online  OAuth
	offline OAuth
	decide  func(*http.Request) bool
	// pinRequired tells the login page to ask for LOCAL_SIGNIN_PIN.
	pinRequired bool
}

func newAuthDelegator(online, offline OAuth, decide func(*http.Request) bool) *authDelegator {
	return &authDelegator{online: online, offline: offline, decide: decide}
}

func (s *authDelegator) pick(r *http.Request) OAuth {
	if s.decide != nil && s.decide(r) {
		return s.offline
	}
	return s.online
}

func (s *authDelegator) HandleLogin(w http.ResponseWriter, r *http.Request) {
	s.pick(r).HandleLogin(w, r)
}

func (s *authDelegator) HandleCallback(w http.ResponseWriter, r *http.Request) {
	s.pick(r).HandleCallback(w, r)
}

func (s *authDelegator) HandleLogout(w http.ResponseWriter, r *http.Request) {
	s.pick(r).HandleLogout(w, r)
}

func (s *authDelegator) HandleMe(w http.ResponseWriter, r *http.Request) {
	s.pick(r).HandleMe(w, r)
}

func (s *authDelegator) HandleOfflineStart(w http.ResponseWriter, r *http.Request) {
	if s.decide == nil || !s.decide(r) {
		writeJSONAuthError(w, http.StatusForbidden, "local sign-in is not available for this request")
		return
	}
	if h, ok := s.offline.(OfflineAuth); ok {
		h.HandleOfflineStart(w, r)
		return
	}
	writeJSONAuthError(w, http.StatusNotFound, "offline start not available")
}

// HandleMode describes the sign-in path selected for this request without creating a session.
func (s *authDelegator) HandleMode(w http.ResponseWriter, r *http.Request) {
	mode := AuthModeGoogle
	if s.decide != nil && s.decide(r) {
		mode = AuthModeLocal
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(authModeResponse{Mode: mode, PinRequired: mode == AuthModeLocal && s.pinRequired})
}

func (s *authDelegator) RegisterRoutes(registrar RouteRegistrar) {
	base := "/api/auth"
	registrar.PublicGET(base+"/mode", http.HandlerFunc(s.HandleMode))
	registrar.PublicPOST(base+"/login", http.HandlerFunc(s.HandleLogin))
	registrar.PublicPOST(base+"/logout", http.HandlerFunc(s.HandleLogout))
	registrar.PublicGET(base+"/callback", http.HandlerFunc(s.HandleCallback))
	registrar.PublicGET(base+"/offline/start", http.HandlerFunc(s.HandleOfflineStart))
	registrar.PublicPOST(base+"/offline/start", http.HandlerFunc(s.HandleOfflineStart))
	registrar.GET(base+"/me", http.HandlerFunc(s.HandleMe))
}

// HandleServiceToken handles service token requests for machine-to-machine authentication.
type serviceTokenRequest struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

type serviceTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
}

// ServiceTokenHandler issues bearer tokens for configured service clients
// (SERVICE_CLIENTS / SERVICE_SECRET_<id>). Failed attempts are limited per client address:
// after 5 failures in a minute the address receives 429 with Retry-After until the minute ends.
// Successful requests are never limited. Each outcome is logged with the client id only.
func (p *Provider) ServiceTokenHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client := utils.ClientKey(r)
		if blocked, retry := p.tokenFailures.Blocked(client); blocked {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			writeJSONAuthError(w, http.StatusTooManyRequests, "too many failed attempts")
			return
		}

		var req serviceTokenRequest

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONAuthError(w, http.StatusBadRequest, "invalid request")
			return
		}

		if !utils.ValidateServiceCredentials(req.ClientID, req.ClientSecret) {
			p.tokenFailures.Fail(client)
			utils.LogWarnf("Service token refused for client id %q from %s", req.ClientID, client)
			writeJSONAuthError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		utils.LogInfof("Service token issued for client id %q", req.ClientID)

		token, err := p.jwt.GenerateJWT(req.ClientID, "Service")
		if err != nil {
			writeJSONAuthError(w, http.StatusInternalServerError, "failed to generate token")
			return
		}

		resp := serviceTokenResponse{
			AccessToken: token,
			ExpiresIn:   int64(p.jwt.cfg.Expiration.Seconds()),
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
}
