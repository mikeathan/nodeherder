// Package backup writes and restores NodeHerder household-state archives.
//
// An archive is a gzip-compressed tar with a versioned manifest, one entry per bbolt
// database, the JSON configuration directory and, optionally, the managed keyring
// volumes. The live path streams bbolt read transactions; the offline path copies files
// while the backend is stopped. Both share the same layout and writer.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"node-herder/utils/storage"
)

// ArchiveVersion is the layout version accepted by Restore. A newer archive is refused
// rather than guessed at, because restore replaces live household data.
const ArchiveVersion = 1

// Archive prefixes for the two managed Docker keyring volumes.
const (
	KeyIntegrationPrefix    = "keys/integration"
	KeyDeviceProviderPrefix = "keys/device-provider"
)

// ErrBusy reports a second concurrent archive request; nothing is written in that case.
var ErrBusy = errors.New("another backup is already running")

// Source is one named database or regular file included in the archive.
//
// Exactly one of Snapshotter and File is set. A database source holds a read transaction
// open from Prepare until the archive is closed. Optional files are skipped when absent.
type Source struct {
	Name        string
	Snapshotter storage.Snapshotter
	File        string
	Optional    bool
}

// Manifest is the first archive entry. It carries no household data or secrets.
type Manifest struct {
	ArchiveVersion int      `json:"archive_version"`
	AppVersion     string   `json:"app_version"`
	CreatedAt      string   `json:"created_at"`
	IncludeKeys    bool     `json:"include_keys"`
	Sources        []string `json:"sources"`
}

type entry struct {
	name  string
	size  int64
	mode  int64
	write func(io.Writer) (int64, error)
	close func() error
}

// Archive owns the open snapshot transactions and entries of one prepared backup.
type Archive struct {
	manifest Manifest
	entries  []entry
	release  func()
	closed   bool
}

// Service prepares live archives from injected database owners. One archive may run at a
// time; the lock is released by Archive.Close.
type Service struct {
	version    string
	configRoot string
	sources    []Source
	mu         sync.Mutex
	busy       bool
	clock      func() time.Time
}

// NewService builds a live backup service. configRoot is the configuration directory
// included under configs/; sources name the databases to snapshot.
func NewService(version, configRoot string, sources ...Source) *Service {
	return &Service{
		version:    version,
		configRoot: configRoot,
		sources:    sources,
		clock:      time.Now,
	}
}

// Version returns the application version recorded in the archive manifest.
func (s *Service) Version() string { return s.version }

// Prepare opens every snapshot and lists archive entries before any byte is written, so a
// failure can still be reported as a server error. Callers must Close the result.
func (s *Service) Prepare() (*Archive, error) {
	if !s.acquire() {
		return nil, ErrBusy
	}
	entries, names, err := buildEntries(s.sources)
	if err != nil {
		s.release()
		return nil, err
	}
	configEntries, err := walkFiles(s.configRoot, "configs", skipRestoreTransients)
	if err != nil {
		closeEntries(entries)
		s.release()
		return nil, err
	}
	entries = append(entries, configEntries...)
	names = append(names, "configs")
	return &Archive{
		manifest: Manifest{
			ArchiveVersion: ArchiveVersion,
			AppVersion:     s.version,
			CreatedAt:      s.clock().UTC().Format(time.RFC3339),
			Sources:        names,
		},
		entries: entries,
		release: s.release,
	}, nil
}

func (s *Service) acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return false
	}
	s.busy = true
	return true
}

func (s *Service) release() {
	s.mu.Lock()
	s.busy = false
	s.mu.Unlock()
}

// Close releases every open snapshot and the single-flight lock. It is idempotent.
func (a *Archive) Close() {
	if a == nil || a.closed {
		return
	}
	a.closed = true
	closeEntries(a.entries)
	if a.release != nil {
		a.release()
	}
}

// StreamTo streams the prepared archive. It does not close the archive; callers defer Close.
func (a *Archive) StreamTo(w io.Writer) error {
	gzipWriter, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return fmt.Errorf("create gzip stream: %w", err)
	}
	tarWriter := tar.NewWriter(gzipWriter)

	manifest, err := json.Marshal(a.manifest)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := writeEntry(tarWriter, entry{
		name:  "manifest.json",
		size:  int64(len(manifest)),
		mode:  0o644,
		write: func(out io.Writer) (int64, error) { return io.Copy(out, bytes.NewReader(manifest)) },
	}); err != nil {
		return err
	}
	for _, item := range a.entries {
		if err := writeEntry(tarWriter, item); err != nil {
			return err
		}
	}
	if err := tarWriter.Close(); err != nil {
		return fmt.Errorf("close tar stream: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		return fmt.Errorf("close gzip stream: %w", err)
	}
	return nil
}

func writeEntry(tw *tar.Writer, item entry) error {
	header := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     item.name,
		Size:     item.size,
		Mode:     item.mode,
		ModTime:  time.Now().UTC(),
	}
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("write %s header: %w", item.name, err)
	}
	written, err := item.write(tw)
	if err != nil {
		return fmt.Errorf("write %s: %w", item.name, err)
	}
	if written != item.size {
		return fmt.Errorf("write %s: wrote %d bytes, expected %d", item.name, written, item.size)
	}
	return nil
}

func buildEntries(sources []Source) ([]entry, []string, error) {
	entries := make([]entry, 0, len(sources))
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		name, err := archiveName(source.Name)
		if err != nil {
			closeEntries(entries)
			return nil, nil, err
		}
		if source.Optional && source.File != "" {
			if _, err := os.Stat(source.File); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		// Directory sources (spec 106: DATA_DIR/automations recipes) expand
		// to one entry per file under data/<name>/, reusing the configs
		// walk semantics (handles pinned at Prepare time, rename-safe).
		if source.Snapshotter == nil && source.File != "" {
			if info, err := os.Stat(source.File); err == nil && info.IsDir() {
				dirEntries, err := walkFiles(source.File, "data/"+name, skipAutomationTransients)
				if err != nil {
					closeEntries(entries)
					return nil, nil, err
				}
				entries = append(entries, dirEntries...)
				names = append(names, source.Name)
				continue
			}
		}
		item, err := openSource(source, "data/"+name)
		if err != nil {
			closeEntries(entries)
			return nil, nil, err
		}
		entries = append(entries, item)
		names = append(names, source.Name)
	}
	return entries, names, nil
}

func openSource(source Source, archiveName string) (entry, error) {
	switch {
	case source.Snapshotter != nil && source.File != "":
		return entry{}, fmt.Errorf("source %s sets both a snapshot and a file", source.Name)
	case source.Snapshotter != nil:
		snapshot, err := source.Snapshotter.Snapshot()
		if err != nil {
			return entry{}, fmt.Errorf("snapshot %s: %w", source.Name, err)
		}
		return entry{
			name:  archiveName,
			size:  snapshot.Size,
			mode:  0o600,
			write: snapshot.WriteTo,
			close: snapshot.Close,
		}, nil
	case source.File != "":
		return fileEntry(archiveName, source.File)
	default:
		return entry{}, fmt.Errorf("source %s has no snapshot or file", source.Name)
	}
}

// fileEntry opens the file now and keeps the handle until the archive closes, so a
// concurrent atomic replacement cannot change the bytes between sizing and streaming.
func fileEntry(archiveName, readPath string) (entry, error) {
	// #nosec G304 -- readPath is a walked file under the configured data/config/key root.
	handle, err := os.Open(readPath)
	if err != nil {
		return entry{}, err
	}
	info, err := handle.Stat()
	if err != nil {
		_ = handle.Close()
		return entry{}, err
	}
	if !info.Mode().IsRegular() {
		_ = handle.Close()
		return entry{}, fmt.Errorf("%s is not a regular file", readPath)
	}
	closed := false
	return entry{
		name: archiveName,
		size: info.Size(),
		mode: int64(info.Mode().Perm()),
		write: func(out io.Writer) (int64, error) {
			if _, err := handle.Seek(0, io.SeekStart); err != nil {
				return 0, err
			}
			return io.CopyN(out, handle, info.Size())
		},
		close: func() error {
			if closed {
				return nil
			}
			closed = true
			return handle.Close()
		},
	}, nil
}

// Offline prepares the same archive layout from closed files. The caller must have
// stopped the backend: bbolt files are only consistent when no writer holds them.
//
// keyDirs maps an archive prefix (for example "keys/integration") to a managed key
// directory. An empty map excludes keyrings and records include_keys=false.
func Offline(version, dataDir, configRoot string, keyDirs map[string]string) (*Archive, error) {
	if err := verifyStopped(dataDir); err != nil {
		return nil, err
	}
	entries, err := walkFiles(dataDir, "data", skipOfflineDataBackups)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no data files found in %s; start the backend once before backing up", dataDir)
	}
	configEntries, err := walkFiles(configRoot, "configs", skipRestoreTransients)
	if err != nil {
		closeEntries(entries)
		return nil, err
	}
	entries = append(entries, configEntries...)

	prefixes := sortedKeys(keyDirs)
	for _, prefix := range prefixes {
		if _, err := os.Stat(keyDirs[prefix]); err != nil {
			closeEntries(entries)
			return nil, fmt.Errorf("managed key directory %s: %w", prefix, err)
		}
		keyEntries, err := walkFiles(keyDirs[prefix], prefix, skipRestoreTransients)
		if err != nil {
			closeEntries(entries)
			return nil, err
		}
		entries = append(entries, keyEntries...)
	}
	names := make([]string, 0, len(entries)+1)
	names = append(names, "data", "configs")
	if len(prefixes) > 0 {
		names = append(names, prefixes...)
	}
	return &Archive{
		manifest: Manifest{
			ArchiveVersion: ArchiveVersion,
			AppVersion:     version,
			CreatedAt:      time.Now().UTC().Format(time.RFC3339),
			IncludeKeys:    len(prefixes) > 0,
			Sources:        names,
		},
		entries: entries,
	}, nil
}

// walkFiles lists regular files below root with prefix/relative names. Symlinks are
// resolved only when their target stays inside root, so a configuration symlink cannot
// pull unrelated host files into an archive.
func walkFiles(root, prefix string, skip func(string) bool) ([]entry, error) {
	if root == "" {
		return nil, nil
	}
	info, err := os.Stat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", root, err)
	}
	var entries []entry
	err = filepath.WalkDir(realRoot, func(current string, dirEntry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if dirEntry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(realRoot, current)
		if err != nil {
			return err
		}
		if skip != nil && skip(relative) {
			return nil
		}
		readPath := current
		fileInfo, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if fileInfo.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(current)
			if err != nil {
				return fmt.Errorf("resolve symlink %s: %w", current, err)
			}
			if !within(realRoot, resolved) {
				return fmt.Errorf("symlink %s points outside %s", current, root)
			}
			readPath = resolved
			fileInfo, err = os.Stat(resolved)
			if err != nil {
				return err
			}
		}
		if !fileInfo.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", current)
		}
		item, err := fileEntry(prefix+"/"+filepath.ToSlash(relative), readPath)
		if err != nil {
			return err
		}
		entries = append(entries, item)
		return nil
	})
	if err != nil {
		// A later walk error must not leak the file handles opened for earlier entries.
		closeEntries(entries)
		return nil, err
	}
	return entries, nil
}

func within(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

// skipOfflineDataBackups excludes the scheduled-backup/staged-restore subtree
// from offline archives (spec 103 review M2): including it would bloat offline
// archives by up to retention×backup size and resurrect a staged restore on
// the restored hub. The live path never walks DATA_DIR (explicit sources), so
// it is unaffected. Restore transients stay skipped as before.
func skipOfflineDataBackups(relative string) bool {
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) > 0 && parts[0] == BackupsDirName {
		return true
	}
	// Offline walks the whole data tree, including automations/ — apply the
	// live path's atomic-write temp skip there too (spec 106).
	if strings.HasPrefix(filepath.Base(relative), ".automation-") {
		return true
	}
	return skipRestoreTransients(relative)
}

// skipAutomationTransients skips atomic-write temp files inside the
// automations directory while keeping real recipes and the migration
// marker (whose presence stops legacy re-migration after a restore).
func skipAutomationTransients(relative string) bool {
	base := filepath.Base(relative)
	if strings.HasPrefix(base, ".automation-") {
		return true
	}
	return skipRestoreTransients(relative)
}

func skipRestoreTransients(relative string) bool {
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if strings.HasPrefix(part, ".restore-") || strings.HasSuffix(part, ".compact-tmp") {
			return true
		}
	}
	return false
}

func archiveName(name string) (string, error) {
	clean := path.Clean(filepath.ToSlash(name))
	if clean == "." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", fmt.Errorf("invalid archive source name %q", name)
	}
	return clean, nil
}

func closeEntries(entries []entry) {
	for _, item := range entries {
		if item.close != nil {
			_ = item.close()
		}
	}
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
