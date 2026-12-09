package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	bolt "go.etcd.io/bbolt"
)

// CompactionResult reports one database's size before and after compaction.
type CompactionResult struct {
	Path   string
	Before int64
	After  int64
}

// CompactTempSuffix is appended to a database path while a compacted copy is built.
const CompactTempSuffix = ".compact-tmp"

// compactTxMaxSize bounds one destination write transaction in bbolt.Compact. One MiB
// keeps memory bounded while still producing few transactions for a home-sized database.
const compactTxMaxSize = 1 << 20

// CompactFile rewrites one closed bbolt file so freed pages leave the file. It refuses
// symlinks and non-regular files, checks free space for a second copy, copies into a
// temporary file beside the original, syncs it, preserves ownership/mode, atomically
// renames it over the original and fsyncs the directory. Failures before the rename leave
// the original readable and remove the temporary file; a directory-sync failure after the
// rename reports durability while the compacted file remains readable. The caller must not
// hold the file open.
func CompactFile(path string) (CompactionResult, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return CompactionResult{}, fmt.Errorf("inspect %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return CompactionResult{}, fmt.Errorf("%s is a symlink; compact the target explicitly instead", path)
	}
	if !info.Mode().IsRegular() {
		return CompactionResult{}, fmt.Errorf("%s is not a regular file", path)
	}
	if err := requireFreeSpace(filepath.Dir(path), info.Size()); err != nil {
		return CompactionResult{}, err
	}

	src, err := bolt.Open(path, 0600, &bolt.Options{ReadOnly: true, Timeout: time.Second})
	if err != nil {
		return CompactionResult{}, fmt.Errorf("open %s; stop the backend before compacting: %w", path, err)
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

	temp := path + CompactTempSuffix
	if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return CompactionResult{}, fmt.Errorf("remove leftover %s: %w", temp, err)
	}
	dst, err := bolt.Open(temp, 0600, nil)
	if err != nil {
		return CompactionResult{}, fmt.Errorf("create temporary database %s: %w", temp, err)
	}
	cleanup := func() {
		_ = dst.Close()
		_ = os.Remove(temp)
	}

	if err := bolt.Compact(dst, src, compactTxMaxSize); err != nil {
		cleanup()
		return CompactionResult{}, fmt.Errorf("compact %s: %w", path, err)
	}
	if err := dst.Sync(); err != nil {
		cleanup()
		return CompactionResult{}, fmt.Errorf("sync %s: %w", temp, err)
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(temp)
		return CompactionResult{}, fmt.Errorf("close %s: %w", temp, err)
	}
	// Release the source lock before replacing its path; the rename itself is atomic.
	if err := closeSource(); err != nil {
		_ = os.Remove(temp)
		return CompactionResult{}, fmt.Errorf("close %s: %w", path, err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		// Preserve ownership so a root-run compaction does not leave the database owned by
		// root, which the non-root backend could no longer open.
		if err := os.Chown(temp, int(stat.Uid), int(stat.Gid)); err != nil && os.Geteuid() != int(stat.Uid) {
			_ = os.Remove(temp)
			return CompactionResult{}, fmt.Errorf("preserve ownership for %s: %w", path, err)
		}
	}
	if err := os.Chmod(temp, info.Mode().Perm()); err != nil {
		_ = os.Remove(temp)
		return CompactionResult{}, fmt.Errorf("preserve mode for %s: %w", path, err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return CompactionResult{}, fmt.Errorf("replace %s: %w", path, err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		// The rename already happened; report durability so the operator can decide.
		return CompactionResult{}, fmt.Errorf("sync directory for %s: %w", path, err)
	}

	after, err := os.Stat(path)
	if err != nil {
		return CompactionResult{}, fmt.Errorf("measure compacted %s: %w", path, err)
	}
	return CompactionResult{Path: path, Before: info.Size(), After: after.Size()}, nil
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

// syncDirectory fsyncs a directory so the preceding rename survives a power cut.
func syncDirectory(dir string) error {
	handle, err := os.Open(dir) //nolint:gosec // directory being synced, not user content
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}
