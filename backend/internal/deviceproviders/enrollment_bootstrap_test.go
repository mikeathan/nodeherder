package deviceproviders

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"node-herder/repository"
)

func TestOpenConfiguredEnrollmentsMissingKeyFailsClosed(t *testing.T) {
	data, keys := t.TempDir(), t.TempDir()
	if err := os.Chmod(keys, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", keys)
	r, err := OpenConfiguredEnrollments(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(keys, "device-provider-keyring.json")); err != nil {
		t.Fatal(err)
	}
	if r, err := OpenConfiguredEnrollments(data); err == nil {
		_ = r.Close()
		t.Fatal("missing key was silently replaced")
	}
}

func TestOpenConfiguredEnrollmentsRejectsRelativeKeyDirectory(t *testing.T) {
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", "relative")
	if r, err := OpenConfiguredEnrollments(t.TempDir()); err == nil {
		_ = r.Close()
		t.Fatal("relative key directory accepted")
	}
}

func TestOpenConfiguredEnrollmentsMigratesLegacyKeyring(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", "")

	directory, err := DefaultDeviceProviderKeyringDir()
	if err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Dir(directory)
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyring, err := json.Marshal(repository.IntegrationKeyring{
		ActiveKeyID: "legacy",
		Keys:        map[string]string{"legacy": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))},
	})
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(legacyDir, "device-provider-keyring.json")
	if err := os.WriteFile(legacy, keyring, 0o600); err != nil {
		t.Fatal(err)
	}

	r, err := OpenConfiguredEnrollments(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(directory, "device-provider-keyring.json")); err != nil {
		t.Fatalf("migrated keyring missing: %v", err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy keyring was not moved")
	}
}

func TestMigrateLegacyDeviceProviderKeyringKeepsExistingNewKey(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "nodeherder", "device-provider")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(filepath.Dir(directory), "device-provider-keyring.json")
	if err := os.WriteFile(legacy, []byte("legacy-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(directory, "device-provider-keyring.json")
	if err := os.WriteFile(current, []byte("current-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyDeviceProviderKeyring(directory); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(current)
	if err != nil || string(content) != "current-key" {
		t.Fatalf("existing key was replaced: %q, %v", content, err)
	}
	if err := migrateLegacyDeviceProviderKeyring(directory); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(current)
	if err != nil || string(content) != "current-key" {
		t.Fatalf("second migration changed the key: %q, %v", content, err)
	}
}

func TestMigrateLegacyDeviceProviderKeyringRejectsOversizedSource(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "nodeherder", "device-provider")
	if err := os.MkdirAll(filepath.Dir(directory), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(filepath.Dir(directory), "device-provider-keyring.json")
	if err := os.WriteFile(legacy, make([]byte, maxLegacyKeyringBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyDeviceProviderKeyring(directory); err == nil {
		t.Fatal("oversized legacy keyring was accepted")
	}
}
