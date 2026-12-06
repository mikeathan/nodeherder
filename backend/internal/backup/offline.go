package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

// verifyStopped proves no process holds a writable handle on any database below dir.
// bbolt read-only opens take a shared lock, so a running hub makes them time out. This is
// what makes the offline copy consistent rather than a live file copy.
func verifyStopped(dir string) error {
	if dir == "" {
		return errors.New("data directory is required")
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	walkRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", dir, err)
	}
	return filepath.WalkDir(walkRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, relErr := filepath.Rel(walkRoot, path)
		if relErr == nil && skipRestoreTransients(relative) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || filepath.Ext(path) != ".db" {
			return nil
		}
		db, err := bolt.Open(path, 0600, &bolt.Options{ReadOnly: true, Timeout: time.Second})
		if err != nil {
			if errors.Is(err, berrors.ErrTimeout) {
				return fmt.Errorf("database %s is in use; stop the backend before backup or restore: %w", path, err)
			}
			return fmt.Errorf("database %s cannot be read as bbolt; repair or remove it before backup or restore: %w", path, err)
		}
		return db.Close()
	})
}
