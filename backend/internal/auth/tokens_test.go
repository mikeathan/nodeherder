package auth_test

import (
	"node-herder/internal/auth"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestGenerateAndValidateJWT(t *testing.T) {
	t.Setenv("JWT_SECRET_KEY", "test-secret")
	cfg := auth.WithDefaultJWTConfig()
	jwtService := auth.NewJWTService(cfg)

	userID := "123"
	username := "test"

	// Generate token
	token, err := jwtService.GenerateJWT(userID, username)
	if err != nil {
		t.Fatalf("failed to generate JWT: %v", err)
	}

	if token == "" {
		t.Fatal("generated token is empty")
	}

	// Validate token
	claims, err := jwtService.ValidateJWT(token)
	if err != nil {
		t.Fatalf("failed to validate JWT: %v", err)
	}

	if claims.UserID != userID {
		t.Errorf("expected UserID %s, got %s", userID, claims.UserID)
	}

	if claims.Username != username {
		t.Errorf("expected Username %s, got %s", username, claims.Username)
	}
}

func TestValidateJWT_InvalidToken(t *testing.T) {
	t.Setenv("JWT_SECRET_KEY", "test-secret")
	cfg := auth.WithDefaultJWTConfig()
	jwtService := auth.NewJWTService(cfg)

	invalidToken := "not.a.valid.token"

	_, err := jwtService.ValidateJWT(invalidToken)
	if err == nil {
		t.Fatal("expected error for invalid token, got nil")
	}
}

func TestValidateJWT_TamperedToken(t *testing.T) {
	t.Setenv("JWT_SECRET_KEY", "test-secret")
	cfg := auth.WithDefaultJWTConfig()
	jwtService := auth.NewJWTService(cfg)

	userID := "123"
	username := "test"
	token, _ := jwtService.GenerateJWT(userID, username)

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatal("token does not have 3 parts")
	}
	parts[1] = "tampered"
	tamperedToken := strings.Join(parts, ".")

	_, err := jwtService.ValidateJWT(tamperedToken)
	if err == nil {
		t.Fatal("expected error for tampered token, got nil")
	}
}

func TestValidateJWT_ExpiredToken(t *testing.T) {
	cfg := auth.JWTConfig{
		Secret:     []byte("test_secret"),
		Expiration: -time.Hour,
	}
	jwtService := auth.NewJWTService(cfg)

	userID := "123"
	username := "test"
	token, err := jwtService.GenerateJWT(userID, username)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	_, err = jwtService.ValidateJWT(token)
	if err == nil {
		t.Fatal("expected error for expired token, got nil")
	}
}

func TestValidateJWTRejectsForeignTokens(t *testing.T) {
	secret := []byte("validate-test-secret-validate-test-secret")
	service := auth.NewJWTService(auth.JWTConfig{Secret: secret, Expiration: time.Hour})
	claims := func(issuer string, expires *jwt.NumericDate) auth.Claims {
		return auth.Claims{UserID: "u", Username: "U", RegisteredClaims: jwt.RegisteredClaims{Issuer: issuer, ExpiresAt: expires}}
	}
	future := jwt.NewNumericDate(time.Now().Add(time.Hour))
	sign := func(method jwt.SigningMethod, c auth.Claims, key any) string {
		token, err := jwt.NewWithClaims(method, c).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, tc := range []struct {
		name  string
		token string
		ok    bool
	}{
		{name: "own HS256 token", token: sign(jwt.SigningMethodHS256, claims(auth.Issuer, future), secret), ok: true},
		{name: "within leeway", token: sign(jwt.SigningMethodHS256, claims(auth.Issuer, jwt.NewNumericDate(time.Now().Add(-10*time.Second))), secret), ok: true},
		{name: "expired beyond leeway", token: sign(jwt.SigningMethodHS256, claims(auth.Issuer, jwt.NewNumericDate(time.Now().Add(-time.Minute))), secret)},
		{name: "HS512 with same secret", token: sign(jwt.SigningMethodHS512, claims(auth.Issuer, future), secret)},
		{name: "unsigned alg none", token: sign(jwt.SigningMethodNone, claims(auth.Issuer, future), jwt.UnsafeAllowNoneSignatureType)},
		{name: "other issuer", token: sign(jwt.SigningMethodHS256, claims("someone-else", future), secret)},
		{name: "missing expiry", token: sign(jwt.SigningMethodHS256, claims(auth.Issuer, nil), secret)},
		{name: "other secret", token: sign(jwt.SigningMethodHS256, claims(auth.Issuer, future), []byte("different-secret-different-secret!!")), ok: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.ValidateJWT(tc.token)
			if (err == nil) != tc.ok {
				t.Fatalf("ValidateJWT err=%v, want ok=%v", err, tc.ok)
			}
		})
	}
}
