package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"node-herder/utils"

	"github.com/golang-jwt/jwt/v5"
)

// =========================
// JWT service and claims
// =========================

const Issuer = "nodeherder"

type Claims struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

type JWTConfig struct {
	Secret     []byte
	Expiration time.Duration
}

type JWTService struct {
	cfg *JWTConfig
}

// MinJWTSecretBytes is the recommended minimum HS256 secret length (RFC 7518 §3.2).
const MinJWTSecretBytes = 32

// tokenLeeway tolerates small clock differences when validating exp/iat.
const tokenLeeway = 30 * time.Second

// WithDefaultJWTConfig reads JWT_SECRET_KEY and returns a 24-hour session configuration. It
// panics when the secret is unset (startup cannot continue) and logs a warning, without
// refusing to start, when the secret is shorter than MinJWTSecretBytes.
func WithDefaultJWTConfig() JWTConfig {

	secret, err := utils.GetJwtSecretKey()
	if err != nil {
		utils.LogError("JWT_SECRET_KEY is not set")
		panic("JWT_SECRET_KEY is not set")
	}
	if len(secret) < MinJWTSecretBytes {
		utils.LogWarnf("JWT_SECRET_KEY is %d bytes; use at least %d random bytes (for example: openssl rand -base64 48)", len(secret), MinJWTSecretBytes)
	}

	return JWTConfig{
		Secret:     secret,
		Expiration: 24 * time.Hour,
	}
}

func NewJWTService(cfg JWTConfig) *JWTService {
	return &JWTService{
		cfg: &cfg,
	}
}

func (s *JWTService) GenerateJWT(userID, username string) (string, error) {
	token, _, err := s.generateJWT(userID, username)
	return token, err
}

func (s *JWTService) generateJWT(userID, username string) (string, time.Time, error) {
	claims := Claims{
		UserID:   userID,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.cfg.Expiration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    Issuer,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.cfg.Secret)
	return signed, claims.ExpiresAt.Time, err
}

// ValidateJWT parses tokenStr and returns its claims. Only HS256 tokens issued by this
// service (Issuer) are accepted; expiry is enforced with a 30-second leeway. Any other
// algorithm, issuer, a missing expiry or a bad signature returns an error.
func (s *JWTService) ValidateJWT(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		return s.cfg.Secret, nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(Issuer),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(tokenLeeway),
	)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}

// =========================
// Cookie helpers
// =========================

// setStateCookie stores the OAuth 2.0 state parameter in an HttpOnly cookie for CSRF protection.
func setStateCookie(w http.ResponseWriter, r *http.Request, state string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieNameOAuthState,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookies(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300, // 5 minutes expiry
	})
}

// setPKCECookie stores the PKCE code_verifier bound to a state value (format: state.verifier).
func setPKCECookie(w http.ResponseWriter, r *http.Request, state, verifier string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieNameOAuthPKCE,
		Value:    state + "." + verifier,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookies(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300, // 5 minutes expiry
	})
}

// setSessionCookie persists the user's session (JWT) with HttpOnly and SameSite=Lax.
// TLS termination can require Secure explicitly using AUTH_COOKIE_SECURE=true.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time) {
	// Round up the remaining seconds; JWT validation enforces the precise expiry.
	maxAge := int(time.Until(expiresAt).Seconds()) + 1
	if maxAge <= 0 {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieNameSession,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookies(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
		Expires:  expiresAt,
	})
}

// clearCookie expires a cookie immediately by name.
func clearCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Secure:   secureCookies(r),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
	})
}

// validateStateCookie ensures the received state matches the stored cookie value.
func validateStateCookie(r *http.Request, expectedState string) error {
	c, err := r.Cookie(CookieNameOAuthState)
	if err != nil {
		return errors.New("state cookie missing")
	}
	if c.Value != expectedState {
		return errors.New("state mismatch")
	}
	return nil
}

// extractPKCEVerifierFromCookie parses and validates the PKCE cookie binding and returns the verifier.
func extractPKCEVerifierFromCookie(r *http.Request, expectedState string) (string, error) {
	c, err := r.Cookie(CookieNameOAuthPKCE)
	if err != nil || c.Value == "" {
		return "", errors.New("missing PKCE verifier")
	}
	// Expect format: state.verifier
	if dot := strings.IndexByte(c.Value, '.'); dot > 0 {
		cookieState := c.Value[:dot]
		verifier := c.Value[dot+1:]
		if cookieState != expectedState || verifier == "" {
			return "", errors.New("invalid PKCE binding")
		}
		return verifier, nil
	}
	return "", errors.New("invalid PKCE format")
}

// frontendAuthSuccessURL returns the absolute URL to redirect to after successful auth.
func frontendAuthSuccessURL() (string, error) {
	base, err := utils.GetFrontendBaseURL()
	if err != nil {
		return "", err
	}
	return base + "/?auth=success", nil
}

// =========================
// PKCE + OAuth helpers
// =========================

func generateState() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func generatePKCEVerifier(length int) string {
	if length < 43 {
		length = 43
	}
	if length > 128 {
		length = 128
	}
	const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
	b := make([]byte, length)
	rb := make([]byte, length)
	if _, err := rand.Read(rb); err != nil {
		// fallback
		return base64.RawURLEncoding.EncodeToString(rb)
	}
	for i := 0; i < length; i++ {
		b[i] = charset[int(rb[i])%len(charset)]
	}
	return string(b)
}

func generatePKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// secureCookies never trusts caller-supplied protocol headers. TLS terminators can
// explicitly configure the public cookie policy; local HTTP remains supported.
func secureCookies(r *http.Request) bool {
	return r.TLS != nil || os.Getenv("AUTH_COOKIE_SECURE") == "true"
}
