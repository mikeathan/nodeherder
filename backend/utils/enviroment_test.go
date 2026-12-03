package utils_test

import (
	"node-herder/utils"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetJwtSecretKey(t *testing.T) {
	testCases := []struct {
		name    string
		secret  string
		wantErr bool
	}{
		{name: "missing secret", secret: "", wantErr: true},
		{name: "valid secret", secret: "test-secret", wantErr: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET_KEY", testCase.secret)

			secret, err := utils.GetJwtSecretKey()
			if testCase.wantErr {
				assert.Error(t, err)
				assert.Nil(t, secret)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, []byte(testCase.secret), secret)
		})
	}
}

func TestEnsureStorageDirs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DATA_DIR", filepath.Join(root, "nested", "data"))
	t.Setenv("LOGS_DIR", filepath.Join(root, "logs"))
	assert.NoError(t, utils.EnsureStorageDirs())
	assert.DirExists(t, filepath.Join(root, "nested", "data"))
	assert.DirExists(t, filepath.Join(root, "logs"))

	// Spec 075 AC-16: a path that cannot be a directory fails loudly, naming the variable and
	// path, and nothing is created in the temp directory instead.
	blocker := filepath.Join(root, "file")
	assert.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	t.Setenv("DATA_DIR", filepath.Join(blocker, "data"))
	err := utils.EnsureStorageDirs()
	assert.ErrorContains(t, err, "DATA_DIR")
	assert.ErrorContains(t, err, blocker)
	assert.Equal(t, filepath.Join(blocker, "data"), utils.EnsureDir(filepath.Join(blocker, "data")), "EnsureDir must not substitute another path")
	assert.NoDirExists(t, filepath.Join(os.TempDir(), blocker, "data"))

	t.Setenv("DATA_DIR", blocker)
	assert.ErrorContains(t, utils.EnsureStorageDirs(), "not a directory")
}

func TestValidateServiceCredentials(t *testing.T) {
	testCases := []struct {
		name         string
		clients      string
		secrets      map[string]string
		clientID     string
		clientSecret string
		expected     bool
	}{
		{
			name:         "missing clients",
			clients:      "",
			clientID:     "service-a",
			clientSecret: "secret-a",
			expected:     false,
		},
		{
			name:         "client listed but secret missing",
			clients:      "service-a",
			clientID:     "service-a",
			clientSecret: "secret-a",
			expected:     false,
		},
		{
			name:         "client listed but secret mismatch",
			clients:      "service-a",
			secrets:      map[string]string{"service-a": "secret-a"},
			clientID:     "service-a",
			clientSecret: "wrong",
			expected:     false,
		},
		{
			name:         "matches configured client",
			clients:      "service-a",
			secrets:      map[string]string{"service_a": "secret-a"},
			clientID:     "service-a",
			clientSecret: "secret-a",
			expected:     true,
		},
		{
			name:         "trims client ids and matches second entry",
			clients:      " service-a , service-b ",
			secrets:      map[string]string{"service_b": "secret-b"},
			clientID:     "service-b",
			clientSecret: "secret-b",
			expected:     true,
		},
		{
			name:         "handles client id with hyphens by mapping to underscores",
			clients:      "llm-proxy",
			secrets:      map[string]string{"llm_proxy": "secret-proxy"},
			clientID:     "llm-proxy",
			clientSecret: "secret-proxy",
			expected:     true,
		},
		{
			name:         "secret prefix does not match",
			clients:      "service-a",
			secrets:      map[string]string{"service_a": "secret-a"},
			clientID:     "service-a",
			clientSecret: "secret",
			expected:     false,
		},
		{
			name:         "another client's secret does not match",
			clients:      "service-a,service-b",
			secrets:      map[string]string{"service_a": "secret-a", "service_b": "secret-b"},
			clientID:     "service-a",
			clientSecret: "secret-b",
			expected:     false,
		},
		{
			name:         "empty secret never matches",
			clients:      "service-a",
			secrets:      map[string]string{"service_a": "secret-a"},
			clientID:     "service-a",
			clientSecret: "",
			expected:     false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("SERVICE_CLIENTS", testCase.clients)
			for id, secret := range testCase.secrets {
				t.Setenv("SERVICE_SECRET_"+id, secret)
			}

			ok := utils.ValidateServiceCredentials(testCase.clientID, testCase.clientSecret)
			assert.Equal(t, testCase.expected, ok)
		})
	}
}
