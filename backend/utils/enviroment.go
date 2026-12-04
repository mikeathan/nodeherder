package utils

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

var supporteEnvironments = []string{"production", "staging", "development"}

func GetFrontendBaseURL() (string, error) {
	env := os.Getenv("APP_ENV")

	for _, e := range supporteEnvironments {
		if e == env {
			url := os.Getenv("FRONTEND_BASE_URL")
			if url == "" {
				return "", fmt.Errorf("FRONTEND_BASE_URL is not set for APP_ENV=%q", env)
			}

			return url, nil
		}
	}

	return "", fmt.Errorf("unknown APP_ENV value: %q", env)
}

func GetJwtSecretKey() ([]byte, error) {
	secret := os.Getenv("JWT_SECRET_KEY")
	if secret == "" {
		return nil, fmt.Errorf("JWT_SECRET_KEY is not set")
	}
	return []byte(secret), nil
}

// ValidateServiceCredentials checks if the provided client ID and secret
// match any of the configured service clients in the environment variables.
// Comparison is constant-time over SHA-256 digests and visits every configured
// client, so neither the secret length nor which client matched leaks through timing.
func ValidateServiceCredentials(clientID, clientSecret string) bool {
	raw := os.Getenv("SERVICE_CLIENTS")
	if raw == "" || clientID == "" || clientSecret == "" {
		return false
	}
	givenID := sha256.Sum256([]byte(clientID))
	givenSecret := sha256.Sum256([]byte(clientSecret))
	matched := 0
	for _, id := range strings.Split(raw, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}

		secret := os.Getenv("SERVICE_SECRET_" + strings.ReplaceAll(id, "-", "_"))
		if secret == "" {
			continue
		}

		wantID := sha256.Sum256([]byte(id))
		wantSecret := sha256.Sum256([]byte(secret))
		matched |= subtle.ConstantTimeCompare(givenID[:], wantID[:]) & subtle.ConstantTimeCompare(givenSecret[:], wantSecret[:])
	}

	return matched == 1
}

func GetAuthLocalOfflineMode() bool {
	mode := os.Getenv("OFFLINE_STRICT_LOCAL")
	return mode == "true"
}

func GetAuthCallbackURL(port int) (string, error) {
	env := os.Getenv("APP_ENV")

	for _, e := range supporteEnvironments {
		if e == env {
			url := os.Getenv("OAUTH_CALLBACK_URL")
			if url == "" {
				return "", fmt.Errorf("OAUTH_CALLBACK_URL is not set for APP_ENV=%q", env)
			}

			callbackURL := strings.ReplaceAll(url, "{PORT}", strconv.Itoa(port))
			return callbackURL, nil
		}
	}

	return "", fmt.Errorf("unknown APP_ENV value: %q", env)
}

func GetFrontendAllowedOrigins() []string {
	originsEnv := os.Getenv("FRONTEND_ALLOWED_ORIGINS")
	if originsEnv == "" {
		return []string{}
	}
	origins := strings.Split(originsEnv, ",")
	for i := range origins {
		origins[i] = strings.TrimSpace(origins[i])
	}

	return origins
}

func GetMQTTBrokerURL() (string, error) {
	mqttURL := os.Getenv("MQTT_URL")
	if mqttURL == "" {
		env := os.Getenv("APP_ENV")
		return "", fmt.Errorf("MQTT_URL is not set for APP_ENV=%q", env)
	}
	return mqttURL, nil
}

func GetMQTTBrokerCredentials() (string, string) {
	username := os.Getenv("MQTT_USER")
	password := os.Getenv("MQTT_PASS")
	return username, password
}

func GetMQTTClientID() string {
	clientID := os.Getenv("MQTT_CLIENT_ID")
	return clientID
}

// GetDataDir returns the data directory path, creating it if needed.
// Uses DATA_DIR env var if set, otherwise defaults to "data".
// This allows running multiple instances pointing to the same database for debugging.
func GetDataDir() string {
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "data"
	}
	return EnsureDir(dataDir)
}

// GetLogsDir returns the logs directory path, creating it if needed.
// Uses LOGS_DIR env var if set, otherwise defaults to "logs".
func GetLogsDir() string {
	logsDir := os.Getenv("LOGS_DIR")
	if logsDir == "" {
		logsDir = "logs"
	}
	return EnsureDir(logsDir)
}

// EnsureDir creates the directory if it doesn't exist and always returns dir unchanged.
// It never substitutes another location: a directory that cannot be created makes the
// caller's open fail with that path, instead of silently keeping data in a temp directory
// that is lost on reboot (spec 075 AC-16). Startup checks both paths with EnsureStorageDirs.
func EnsureDir(dir string) string {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		_ = os.MkdirAll(dir, 0o755)
	}
	return dir
}

// EnsureStorageDirs creates the data (DATA_DIR) and log (LOGS_DIR) directories when missing
// and returns an error naming the path and variable when either cannot be created or is not
// a directory. Call it after loading the environment and before opening any store or log.
func EnsureStorageDirs() error {
	for _, dir := range []struct{ env, fallback string }{{"DATA_DIR", "data"}, {"LOGS_DIR", "logs"}} {
		path := os.Getenv(dir.env)
		if path == "" {
			path = dir.fallback
		}
		if err := os.MkdirAll(path, 0o755); err != nil {
			return fmt.Errorf("%s directory %q cannot be created: %w", dir.env, path, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("%s directory %q: %w", dir.env, path, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s path %q is not a directory", dir.env, path)
		}
	}
	return nil
}

func LoadEnviromentConfig() error {

	// Get the directory where the binary is located
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exeDir := filepath.Dir(exe)

	// Directories searched for env files, in precedence order (godotenv.Load
	// never overrides values that are already set). The working directory is
	// included so `go run .` works, since the binary then lives in a temp dir.
	dirs := []string{exeDir}
	if cwd, err := os.Getwd(); err == nil && cwd != exeDir {
		dirs = append(dirs, cwd)
	}

	for _, dir := range dirs {
		loadEnvFile(filepath.Join(dir, ".env"))
	}

	env := os.Getenv("APP_ENV")
	if env == "" {
		LogWarn("APP_ENV is not set, defaulting to development")
		env = "development"
	}

	// Load env specific file explicitly
	for _, dir := range dirs {
		if loadEnvFile(filepath.Join(dir, ".env."+env)) {
			LogInfo("loaded env file: " + filepath.Join(dir, ".env."+env))
		}
	}
	return nil
}

func loadEnvFile(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	return godotenv.Load(path) == nil
}
