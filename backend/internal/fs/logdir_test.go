package fs_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"node-herder/internal/fs"
)

func TestLogBaseName(t *testing.T) {
	for name, want := range map[string]string{
		"nodeherder.log": "nodeherder.log",
		"logs/nodeherder-2026-12-03T10-00-00.log": "nodeherder-2026-12-03T10-00-00.log",
		"../secret.log":           "",
		"logs/../secret.log":      "",
		"/var/log/syslog.log":     "",
		"other/nodeherder.log":    "",
		"logs/sub/nodeherder.log": "",
		"logs\\nodeherder.log":    "",
		"config.json":             "",
		"logs/":                   "",
		"":                        "",
	} {
		got, err := fs.LogBaseName(name, ".log")
		if want == "" {
			if !errors.Is(err, fs.ErrInvalidLogName) {
				t.Errorf("LogBaseName(%q) = %q, %v; want ErrInvalidLogName", name, got, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("LogBaseName(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
}

func TestLogDirectoryStaysInsideItsDirectory(t *testing.T) {
	parent := t.TempDir()
	logs := filepath.Join(parent, "custom-logs")
	if err := os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(logs, "nodeherder.log"), "current")
	write(filepath.Join(logs, "nodeherder-old.log"), "archived")
	write(filepath.Join(logs, "notes.txt"), "ignored")
	write(filepath.Join(parent, "outside.log"), "secret")
	if err := os.Mkdir(filepath.Join(logs, "nested.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(parent, "outside.log"), filepath.Join(logs, "escape.log")); err != nil {
		t.Fatal(err)
	}
	dir := fs.NewLogDirectory(logs, ".log")

	files, err := dir.ListFilesWithExtension("ignored", ".log")
	if err != nil {
		t.Fatal(err)
	}
	// Wire format unchanged: "logs/<file>", regular files only (no directory, no symlink).
	if want := []string{"logs/nodeherder-old.log", "logs/nodeherder.log"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("list = %v, want %v", files, want)
	}
	if data, err := dir.Load("logs/nodeherder.log"); err != nil || string(data) != "current" {
		t.Fatalf("load = %q, %v", data, err)
	}
	if info, err := dir.Stat("nodeherder-old.log"); err != nil || info.Size() != int64(len("archived")) {
		t.Fatalf("stat = %v, %v", info, err)
	}
	for _, name := range []string{"../outside.log", "escape.log", "logs/escape.log"} {
		if data, err := dir.Load(name); err == nil {
			t.Fatalf("Load(%q) escaped the logs directory: %q", name, data)
		}
	}
	if err := dir.Delete("nested.log"); err == nil {
		t.Fatal("directories must never be deleted")
	}
	if err := dir.Delete("escape.log"); err == nil {
		t.Fatal("symlinks must not be deleted through the log API")
	}

	// A deleted file disappears from the next listing (no stale cache).
	if err := dir.Delete("logs/nodeherder-old.log"); err != nil {
		t.Fatal(err)
	}
	files, _ = dir.ListFilesWithExtension("", ".log")
	if want := []string{"logs/nodeherder.log"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("list after delete = %v, want %v", files, want)
	}
	if _, err := os.Stat(filepath.Join(parent, "outside.log")); err != nil {
		t.Fatalf("file outside the directory must be untouched: %v", err)
	}
}
