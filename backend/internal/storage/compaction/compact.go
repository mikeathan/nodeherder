// Package compaction rewrites bbolt databases so freed pages leave the file.
//
// The offline facade (Directory/Database) requires the hub to be stopped: bbolt allows
// only one process to hold a writable database, and each file is copied to a temporary
// file, synced and renamed over the original. The online coordinator reuses the same
// atomic rewrite through databases' lifecycle gates while the hub is running, including
// the encrypted integration and device-provider repositories (spec 118).
package compaction

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"node-herder/utils/storage"
)

// Result reports one database's size before and after compaction.
type Result = storage.CompactionResult

// Directory compacts every *.db file below dir, including nested provider databases.
// Restore rollback/staging directories and leftover temporary files are skipped.
func Directory(dir string) ([]Result, error) {
	if dir == "" {
		return nil, errors.New("data directory is required")
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	var paths []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr == nil && skipTransient(relative) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".db" {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan data directory: %w", err)
	}
	results := make([]Result, 0, len(paths))
	for _, path := range paths {
		result, err := Database(path)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

// Database compacts one bbolt file. It refuses to start when free space cannot hold a
// second copy, and it reports a locked database with the stop-the-backend remedy.
// The file rewrite itself is owned by utils/storage so the online metrics path can
// reuse it without importing this offline facade.
func Database(path string) (Result, error) {
	return storage.CompactFile(path)
}

// skipTransient ignores restore rollback/staging directories, which may contain old
// database copies that must remain untouched for manual recovery.
func skipTransient(relative string) bool {
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if strings.HasPrefix(part, ".restore-") || strings.HasSuffix(part, storage.CompactTempSuffix) {
			return true
		}
	}
	return false
}
