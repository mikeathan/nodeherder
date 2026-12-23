package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testCredentials(t *testing.T) labCredentials {
	t.Helper()
	hash, err := hashPassword("a-lab-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	return labCredentials{Host: "192.0.2.1", User: "camera-user", Password: "camera-pass", LabPassword: hash}
}

func TestCredentialsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path, keyPath := filepath.Join(dir, "creds"), filepath.Join(dir, "config", "key")
	creds := testCredentials(t)
	if err := saveCredentials(path, keyPath, creds); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := readCredentials(path, keyPath)
	if err != nil || got.User != creds.User || got.Password != creds.Password || got.Host != creds.Host {
		t.Fatalf("unexpected credentials: %+v err=%v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(string(data), "camera-pass") {
		t.Fatal("password stored in plaintext")
	}
	for _, file := range []string{path, keyPath} {
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s must be private: %v %v", file, info, err)
		}
	}
}

func TestReadPrivateFileRepairsPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivateFile(path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions not repaired: %v %v", info, err)
	}
}

func TestUnusableCredentialsAskForSetup(t *testing.T) {
	tests := map[string]func(t *testing.T, path, keyPath string){
		"missing file": func(t *testing.T, path, _ string) { _ = os.Remove(path) },
		"missing key":  func(t *testing.T, _, keyPath string) { _ = os.Remove(keyPath) },
		"other key": func(t *testing.T, _, keyPath string) {
			if err := os.WriteFile(keyPath, make([]byte, 32), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"old passphrase format": func(t *testing.T, path, _ string) {
			if err := os.WriteFile(path, []byte(`{"version":1,"kdf":"pbkdf2-sha256"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path, keyPath := filepath.Join(dir, "creds"), filepath.Join(dir, "key")
			if err := saveCredentials(path, keyPath, testCredentials(t)); err != nil {
				t.Fatalf("save: %v", err)
			}
			damage(t, path, keyPath)
			if _, err := readCredentials(path, keyPath); !errors.Is(err, errSetupRequired) {
				t.Fatalf("expected a setup hint, got %v", err)
			}
		})
	}
}

func TestSetupStoresLoginAndCleansDotEnv(t *testing.T) {
	clearSecrets()
	t.Cleanup(clearSecrets)
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CAMERA_CREDENTIALS_FILE", "")
	t.Setenv("CAMERA_LAB_KEY_FILE", filepath.Join(dir, "config", "key"))
	t.Setenv("CAMERA_HOST", "")
	t.Setenv("CAMERA_USER", "imported")
	t.Setenv("CAMERA_PASSWORD", "imported-pass")
	if err := os.WriteFile(".env", []byte("LISTEN_ADDR=127.0.0.1:1\nCAMERA_USER=imported\nCAMERA_PASSWORD=imported-pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Nothing listens on this port, so setup saves without a camera check.
	cfg := Config{RTSPPort: 1, MotionStreamPath: "/stream8"}
	answers := "127.0.0.1\n\n\na-lab-password\na-lab-password\n"
	if err := runSetup(cfg, bufio.NewReader(strings.NewReader(answers))); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := loadCredentials(&cfg, false); err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.CameraHost != "127.0.0.1" || cfg.CameraID != "camera-127-0-0-1" || cfg.User != "imported" || cfg.Password != "imported-pass" || !cfg.LabPassword.valid() {
		t.Fatalf("unexpected config: host=%s id=%s user=%s", cfg.CameraHost, cfg.CameraID, cfg.User)
	}
	if data, err := os.ReadFile(".env"); err != nil || string(data) != "LISTEN_ADDR=127.0.0.1:1\n" {
		t.Fatalf("unexpected .env: %q %v", data, err)
	}
	before := cfg.LabPassword
	if err := runSetup(cfg, bufio.NewReader(strings.NewReader("\n\nchanged-pass\n\n"))); err != nil {
		t.Fatalf("second setup: %v", err)
	}
	if err := loadCredentials(&cfg, false); err != nil || cfg.Password != "changed-pass" || string(cfg.LabPassword.Hash) != string(before.Hash) {
		t.Fatalf("Enter must keep existing values: %v", err)
	}
}

func TestSetupRejectsShortLabPassword(t *testing.T) {
	var hash passwordHash
	if err := promptLabPassword(bufio.NewReader(strings.NewReader("short\n")), &hash); err == nil || hash.valid() {
		t.Fatal("short password accepted")
	}
}
