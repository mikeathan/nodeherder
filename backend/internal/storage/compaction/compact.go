// Package compaction rewrites bbolt databases so freed pages leave the file.
//
// It is an offline operation: bbolt allows only one process to hold a writable database
// open, so the caller must stop the hub before compacting. Each database is copied to a
// temporary file beside it, synced, and renamed over the original; a failure leaves the
// original readable and removes the temporary file.
package compaction

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Result reports one database's size before and after compaction.
type Result struct {
	Path   string
	Before int64
	After  int64
}

// compactTxMaxSize bounds one destination write transaction in bbolt.Compact. One MiB
// keeps memory bounded while still producing few transactions for a home-sized database.
const compactTxMaxSize = 1 << 20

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
func Database(path string) (Result, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Result{}, fmt.Errorf("inspect %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Result{}, fmt.Errorf("%s is a symlink; compact the target explicitly instead", path)
	}
	if !info.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%s is not a regular file", path)
	}
	if err := requireFreeSpace(filepath.Dir(path), info.Size()); err != nil {
		return Result{}, err
	}

	src, err := bolt.Open(path, 0600, &bolt.Options{ReadOnly: true, Timeout: time.Second})
	if err != nil {
		return Result{}, fmt.Errorf("open %s; stop the backend before compacting: %w", path, err)
	}
	closed := false
	closeSource := func() error {
		if closed {
			return nil
		}
		closed = true
		return src.Close()
	}
	defer func() { _ = closeSource() }()

	temp := path + ".compact-tmp"
	if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("remove leftover %s: %w", temp, err)
	}
	dst, err := bolt.Open(temp, 0600, nil)
	if err != nil {
		return Result{}, fmt.Errorf("create temporary database %s: %w", temp, err)
	}
	cleanup := func() {
		_ = dst.Close()
		_ = os.Remove(temp)
	}

	if err := bolt.Compact(dst, src, compactTxMaxSize); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("compact %s: %w", path, err)
	}
	if err := dst.Sync(); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("sync %s: %w", temp, err)
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(temp)
		return Result{}, fmt.Errorf("close %s: %w", temp, err)
	}
	// Release the source lock before replacing its path; the rename itself is atomic.
	if err := closeSource(); err != nil {
		_ = os.Remove(temp)
		return Result{}, fmt.Errorf("close %s: %w", path, err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		// Preserve ownership so a root-run compaction does not leave the database owned by
		// root, which the non-root backend could no longer open.
		if err := os.Chown(temp, int(stat.Uid), int(stat.Gid)); err != nil && os.Geteuid() != int(stat.Uid) {
			_ = os.Remove(temp)
			return Result{}, fmt.Errorf("preserve ownership for %s: %w", path, err)
		}
	}
	if err := os.Chmod(temp, info.Mode().Perm()); err != nil {
		_ = os.Remove(temp)
		return Result{}, fmt.Errorf("preserve mode for %s: %w", path, err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return Result{}, fmt.Errorf("replace %s: %w", path, err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		// The rename already happened; report durability so the operator can decide.
		return Result{}, fmt.Errorf("sync directory for %s: %w", path, err)
	}

	after, err := os.Stat(path)
	if err != nil {
		return Result{}, fmt.Errorf("measure compacted %s: %w", path, err)
	}
	return Result{Path: path, Before: info.Size(), After: after.Size()}, nil
}

// requireFreeSpace checks the destination filesystem without assuming it can read the
// whole database into memory; nil syscall details are ignored rather than blocking.
func requireFreeSpace(dir string, needed int64) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return nil
	}
	// #nosec G115 -- block counts on supported local filesystems fit int64.
	free := int64(stat.Bavail) * int64(stat.Bsize)
	if free < needed {
		return fmt.Errorf("not enough free space in %s for compaction: need %d bytes, have %d", dir, needed, free)
	}
	return nil
}

func syncDirectory(dir string) error {
	// #nosec G304 -- dir is the configured data directory.
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

// skipTransient ignores restore rollback/staging directories, which may contain old
// database copies that must remain untouched for manual recovery.
func skipTransient(relative string) bool {
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if strings.HasPrefix(part, ".restore-") || strings.HasSuffix(part, ".compact-tmp") {
			return true
		}
	}
	return false
}
