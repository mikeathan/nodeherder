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
	"strings"
	"syscall"
	"time"
)

// maxManifestBytes bounds the manifest so a malformed archive cannot allocate freely.
const maxManifestBytes = 64 << 10

// maxRestoreBytes bounds total extracted payload. It is far above a home hub's data set
// and keeps a corrupt or hostile archive from filling the volume.
const maxRestoreBytes = 32 << 30

// ErrRollbackFailed reports that a restore error occurred and rolling back the
// already-swapped roots also failed, so live directories may hold a mix of old
// and new contents. Callers that must not boot on mixed data (the staged boot
// path, spec 103) check it with errors.Is.
var ErrRollbackFailed = errors.New("restore rollback failed")

// RestoreOptions names the live directories replaced by an archive. KeyDirs maps the
// archive key prefixes to managed key directories; an empty map leaves keys untouched.
type RestoreOptions struct {
	DataDir    string
	ConfigRoot string
	KeyDirs    map[string]string
}

// RestoreResult reports where the previous contents were kept for manual rollback.
type RestoreResult struct {
	DataRollback   string
	ConfigRollback string
	KeyRollbacks   map[string]string
	KeysRestored   bool
}

// Restore validates and extracts an archive, then swaps its contents into place. Nothing
// is replaced until the whole archive has been read and validated. The previous contents
// stay in .restore-old-<timestamp> directories inside each target for manual rollback.
func Restore(archivePath string, options RestoreOptions) (RestoreResult, error) {
	result := RestoreResult{KeyRollbacks: map[string]string{}}
	if options.DataDir == "" {
		return result, errors.New("data directory is required")
	}
	if options.ConfigRoot == "" {
		return result, errors.New("configuration directory is required")
	}
	if err := verifyStopped(options.DataDir); err != nil {
		return result, err
	}
	// #nosec G304 -- archivePath is the operator-supplied archive.
	file, err := os.Open(archivePath)
	if err != nil {
		return result, fmt.Errorf("open archive: %w", err)
	}
	defer func() { _ = file.Close() }()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return result, fmt.Errorf("read gzip stream: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()
	reader := tar.NewReader(gzipReader)

	// Validate the manifest before creating staging directories or touching any target.
	manifest, err := readManifest(reader)
	if err != nil {
		return result, err
	}
	if manifest.ArchiveVersion != ArchiveVersion {
		return result, fmt.Errorf("unsupported archive version %d (this build restores %d)", manifest.ArchiveVersion, ArchiveVersion)
	}
	// #nosec G301 -- bind-mounted directories must stay traversable by the non-root backend.
	if err := os.MkdirAll(options.DataDir, 0o755); err != nil {
		return result, fmt.Errorf("create data directory: %w", err)
	}

	stamp := time.Now().UTC().Format("20060102T150405.000000000")
	staging := map[string]string{}
	cleanup := func() {
		for _, dir := range staging {
			_ = os.RemoveAll(dir)
		}
	}
	defer cleanup()

	dataStage, err := os.MkdirTemp(options.DataDir, ".restore-staging-")
	if err != nil {
		return result, fmt.Errorf("create data staging directory: %w", err)
	}
	staging["data"] = dataStage
	// #nosec G301 -- configuration stays readable by the non-root backend.
	if err := os.MkdirAll(options.ConfigRoot, 0o755); err != nil {
		return result, fmt.Errorf("create configuration directory: %w", err)
	}
	configStage, err := os.MkdirTemp(options.ConfigRoot, ".restore-staging-")
	if err != nil {
		return result, fmt.Errorf("create config staging directory: %w", err)
	}
	staging["configs"] = configStage
	for prefix, dir := range options.KeyDirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return result, fmt.Errorf("create %s directory: %w", prefix, err)
		}
		keyStage, err := os.MkdirTemp(dir, ".restore-staging-")
		if err != nil {
			return result, fmt.Errorf("create %s staging directory: %w", prefix, err)
		}
		staging[prefix] = keyStage
	}

	hasData, hasKeys, err := extractEntries(reader, staging, options.KeyDirs)
	if err != nil {
		return result, err
	}
	if !hasData {
		return result, errors.New("archive contains no data/ entries")
	}
	// Drain the gzip stream so its trailer checksum is verified before any
	// swap: the tar reader stops at the end-of-archive blocks and would
	// otherwise never read the CRC.
	if err := drainGzipStream(gzipReader); err != nil {
		return result, err
	}

	// Post-swap failures roll back every root already swapped (in reverse
	// order) so a failed restore never leaves new databases beside old
	// configuration (spec 103 AC-11, review M6). swapContents already rolls
	// back its own partial work, so roots are recorded only after it succeeds.
	var swapped []swappedRoot
	fail := func(err error) (RestoreResult, error) {
		if rollbackErr := rollbackSwappedRoots(swapped); rollbackErr != nil {
			// Keep the recorded rollback locations in the result so callers can
			// log where the previous contents remain for manual repair.
			return result, fmt.Errorf("%w: rollback failed: %v; original error: %w", ErrRollbackFailed, rollbackErr, err)
		}
		return RestoreResult{}, err
	}

	uid, gid := -1, -1
	if info, err := os.Stat(options.DataDir); err == nil {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(stat.Uid), int(stat.Gid)
		}
	}
	ownerByRoot := map[string][2]int{}
	for _, root := range append([]string{options.DataDir, options.ConfigRoot}, mapValues(options.KeyDirs)...) {
		if root == "" {
			continue
		}
		rootUID, rootGID := uid, gid
		if info, err := os.Stat(root); err == nil {
			if stat, ok := info.Sys().(*syscall.Stat_t); ok {
				rootUID, rootGID = int(stat.Uid), int(stat.Gid)
			}
		}
		ownerByRoot[root] = [2]int{rootUID, rootGID}
	}

	dataRollback := rollbackDir(options.DataDir, stamp)
	dataExchanged, err := swapContents(options.DataDir, dataStage, dataRollback)
	if err != nil {
		return result, fmt.Errorf("replace data: %w", err)
	}
	if dataExchanged {
		swapped = append(swapped, swappedRoot{target: options.DataDir, stage: dataStage, rollback: dataRollback})
		if dir, ok := rollbackDirIfUsed(options.DataDir, stamp); ok {
			result.DataRollback = dir
		}
	}
	if options.ConfigRoot != "" {
		if stage, ok := staging["configs"]; ok {
			configRollback := rollbackDir(options.ConfigRoot, stamp)
			configExchanged, err := swapContents(options.ConfigRoot, stage, configRollback)
			if err != nil {
				return fail(fmt.Errorf("replace configuration: %w", err))
			}
			if configExchanged {
				swapped = append(swapped, swappedRoot{target: options.ConfigRoot, stage: stage, rollback: configRollback})
				if dir, ok := rollbackDirIfUsed(options.ConfigRoot, stamp); ok {
					result.ConfigRollback = dir
				}
			}
		}
	}
	if hasKeys {
		for prefix, stage := range staging {
			if !strings.HasPrefix(prefix, "keys/") {
				continue
			}
			target := options.KeyDirs[prefix]
			if target == "" {
				continue
			}
			keyRollback := rollbackDir(target, stamp)
			keyExchanged, err := swapContents(target, stage, keyRollback)
			if err != nil {
				return fail(fmt.Errorf("replace %s: %w", prefix, err))
			}
			if keyExchanged {
				swapped = append(swapped, swappedRoot{target: target, stage: stage, rollback: keyRollback})
				if dir, ok := rollbackDirIfUsed(target, stamp); ok {
					result.KeyRollbacks[prefix] = dir
				}
				result.KeysRestored = true
			}
		}
	}

	// Persist the directory entries created by the swaps before reporting success.
	for _, root := range append([]string{options.DataDir, options.ConfigRoot}, mapValues(options.KeyDirs)...) {
		if root == "" {
			continue
		}
		if err := syncDirectory(root); err != nil {
			return fail(fmt.Errorf("sync restored directory %s: %w", root, err))
		}
	}

	for _, root := range append([]string{options.DataDir, options.ConfigRoot}, mapValues(options.KeyDirs)...) {
		if root == "" {
			continue
		}
		owner := ownerByRoot[root]
		key := false
		for prefix := range options.KeyDirs {
			if options.KeyDirs[prefix] == root {
				key = true
				break
			}
		}
		if err := chownTree(root, owner[0], owner[1], key); err != nil {
			return fail(fmt.Errorf("restore ownership for %s: %w", root, err))
		}
	}
	return result, nil
}

// swappedRoot records one completed swapContents exchange so Restore can roll
// it back if a later root or step fails.
type swappedRoot struct {
	target   string
	stage    string
	rollback string
}

// rollbackSwappedRoots reverses completed swaps in reverse order. A root whose
// rollback dir is empty (the original tree had no entries, so the forward swap
// recorded nothing to restore) is cleared explicitly: swapContents alone would
// early-return on the empty staging dir without removing restored contents.
func rollbackSwappedRoots(swapped []swappedRoot) error {
	var errs []error
	for i := len(swapped) - 1; i >= 0; i-- {
		root := swapped[i]
		entries, err := os.ReadDir(root.rollback)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("roll back %s: read rollback dir: %w", root.target, err))
			continue
		}
		if err == nil && len(entries) > 0 {
			if _, err := swapContents(root.target, root.rollback, root.stage); err != nil {
				errs = append(errs, fmt.Errorf("roll back %s: %w", root.target, err))
				continue
			}
		} else if err := clearTargetIntoStage(root.target, root.stage); err != nil {
			errs = append(errs, fmt.Errorf("roll back %s: %w", root.target, err))
			continue
		}
		_ = os.Remove(root.rollback)
	}
	return errors.Join(errs...)
}

// clearTargetIntoStage moves every top-level entry of target (except reserved
// .restore-* transients) into stage, leaving target with its original empty
// contents. Used to undo a swap onto an originally empty root.
func clearTargetIntoStage(target, stage string) error {
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".restore-") {
			continue
		}
		if err := os.Rename(filepath.Join(target, entry.Name()), filepath.Join(stage, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// readManifest consumes the first archive entry and decodes it. Requiring the manifest
// first lets Restore reject an archive before creating staging directories.
func readManifest(reader *tar.Reader) (Manifest, error) {
	var manifest Manifest
	header, err := reader.Next()
	if errors.Is(err, io.EOF) {
		return manifest, errors.New("archive is empty")
	}
	if err != nil {
		return manifest, fmt.Errorf("read archive: %w", err)
	}
	if header.Name != "manifest.json" {
		return manifest, errors.New("archive manifest must be the first entry")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, maxManifestBytes+1))
	if err != nil {
		return manifest, fmt.Errorf("read manifest: %w", err)
	}
	if len(raw) > maxManifestBytes {
		return manifest, errors.New("manifest is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("decode manifest: %w", err)
	}
	return manifest, nil
}

// ValidateArchive reads an archive at archivePath and applies the full restore
// safety rules — manifest first and well-formed, version supported, entry names
// clean and unique, prefixes supported, regular-file sizes within the restore
// limit, at least one data/ entry — without extracting anything. The second
// result reports whether any keys/ entries are present, so browser staging can
// refuse key-bearing archives (spec 103) while the offline CLI path remains the
// keyed route. It shares walkEntries with Restore so the rules cannot drift.
func ValidateArchive(archivePath string) (Manifest, bool, error) {
	// #nosec G304 -- archivePath is the operator-uploaded staged archive copy.
	file, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, false, fmt.Errorf("open archive: %w", err)
	}
	defer func() { _ = file.Close() }()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return Manifest{}, false, fmt.Errorf("read gzip stream: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()
	reader := tar.NewReader(gzipReader)

	manifest, err := readManifest(reader)
	if err != nil {
		return Manifest{}, false, err
	}
	if manifest.ArchiveVersion != ArchiveVersion {
		return Manifest{}, false, fmt.Errorf("unsupported archive version %d (this build restores %d)", manifest.ArchiveVersion, ArchiveVersion)
	}
	hasData, hasKeys, err := walkEntries(reader, []string{KeyIntegrationPrefix, KeyDeviceProviderPrefix}, func(*tar.Header, string, string) error {
		return nil
	})
	if err != nil {
		return Manifest{}, false, err
	}
	// Drain the gzip stream so its trailer checksum is verified (the tar
	// reader stops at the end-of-archive blocks).
	if err := drainGzipStream(gzipReader); err != nil {
		return Manifest{}, false, err
	}
	if !hasData {
		return Manifest{}, false, errors.New("archive contains no data/ entries")
	}
	return manifest, hasKeys, nil
}

// maxGzipDrainBytes bounds trailing decompression after the tar end blocks.
// It is a var so tests can shrink it; production keeps the restore ceiling
// plus slack for headers.
var maxGzipDrainBytes = int64(maxRestoreBytes) + (1 << 20)

// drainGzipStream reads the gzip stream to EOF (verifying its CRC trailer),
// refusing to decompress more than maxGzipDrainBytes of trailing data. Without
// the cap an authenticated upload could pad the stream with extra gzip members
// and force unbounded decompression work after tar EOF.
func drainGzipStream(reader io.Reader) error {
	n, err := io.Copy(io.Discard, io.LimitReader(reader, maxGzipDrainBytes+1))
	if err != nil {
		return fmt.Errorf("read gzip stream to end: %w", err)
	}
	if n > maxGzipDrainBytes {
		return fmt.Errorf("archive stream exceeds the %d byte limit", maxGzipDrainBytes)
	}
	return nil
}

// entryVisitor handles one validated tar entry. For regular files the reader is
// positioned at the entry body; visitors that do not consume it rely on
// tar.Reader skipping to the next header.
type entryVisitor func(header *tar.Header, name, prefix string) error

// walkEntries consumes the entries after the manifest, applying the shared
// safety rules (clean unique names, supported prefixes, supported types, size
// accounting) and invoking visit per entry. keyPrefixes names the accepted
// keys/ roots beyond data/ and configs/ (Restore passes its configured key
// directories; validation passes the two managed keyring prefixes).
func walkEntries(reader *tar.Reader, keyPrefixes []string, visit entryVisitor) (bool, bool, error) {
	hasData := false
	hasKeys := false
	var total int64
	seen := map[string]struct{}{}
	allowed := append([]string{"data", "configs"}, keyPrefixes...)

	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return hasData, hasKeys, nil
		}
		if err != nil {
			return hasData, hasKeys, fmt.Errorf("read archive: %w", err)
		}
		name, err := cleanEntryName(header.Name)
		if err != nil {
			return hasData, hasKeys, err
		}
		if name == "manifest.json" {
			return hasData, hasKeys, errors.New("duplicate manifest")
		}
		if _, duplicate := seen[name]; duplicate {
			return hasData, hasKeys, fmt.Errorf("duplicate archive entry %q", name)
		}
		seen[name] = struct{}{}

		prefix, ok := entryPrefix(name, allowed)
		if !ok {
			if strings.HasPrefix(name, "keys/") {
				return hasData, hasKeys, fmt.Errorf("archive contains managed keyrings; restore with the managed key directories configured")
			}
			return hasData, hasKeys, fmt.Errorf("unsupported archive entry %q", name)
		}
		// A regular file named exactly like a root prefix is not content under
		// that root; a data-only directory entry must not count as data either
		// (review M3: partial-generation archives must not validate).
		if header.Typeflag == tar.TypeReg && name == prefix {
			return hasData, hasKeys, fmt.Errorf("unsupported archive entry %q", name)
		}
		if prefix == "data" && header.Typeflag == tar.TypeReg {
			hasData = true
		}
		if prefix == "keys" || strings.HasPrefix(prefix, "keys/") {
			hasKeys = true
		}

		switch header.Typeflag {
		case tar.TypeDir:
		case tar.TypeReg:
			if header.Size < 0 || header.Size > int64(maxRestoreBytes)-total {
				return hasData, hasKeys, fmt.Errorf("archive exceeds the %d byte restore limit", int64(maxRestoreBytes))
			}
			total += header.Size
		default:
			return hasData, hasKeys, fmt.Errorf("unsupported entry type for %q", name)
		}

		if err := visit(header, name, prefix); err != nil {
			return hasData, hasKeys, err
		}
	}
}

// entryPrefix returns the longest allowed prefix matching name, where a prefix
// matches the exact name or a path beneath it.
func entryPrefix(name string, prefixes []string) (string, bool) {
	best := ""
	for _, prefix := range prefixes {
		if name == prefix || strings.HasPrefix(name, prefix+"/") {
			if len(prefix) > len(best) {
				best = prefix
			}
		}
	}
	return best, best != ""
}

// extractEntries writes the remaining tar entries into staging and reports whether any
// data or key content was present.
func extractEntries(reader *tar.Reader, staging map[string]string, keyDirs map[string]string) (bool, bool, error) {
	keyPrefixes := make([]string, 0, len(keyDirs))
	for prefix := range keyDirs {
		keyPrefixes = append(keyPrefixes, prefix)
	}
	return walkEntries(reader, keyPrefixes, func(header *tar.Header, name, prefix string) error {
		_, destination, ok := entryDestination(name, staging, keyDirs)
		if !ok {
			return fmt.Errorf("unsupported archive entry %q", name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			// #nosec G301 -- staged configuration must remain traversable by the backend.
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return fmt.Errorf("create directory for %s: %w", name, err)
			}
		case tar.TypeReg:
			// #nosec G301 -- staged configuration must remain traversable by the backend.
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				return fmt.Errorf("create directory for %s: %w", name, err)
			}
			// #nosec G115 -- the tar mode is masked to permission bits before conversion.
			mode := os.FileMode(header.Mode).Perm() & 0o777
			if mode == 0 {
				mode = 0o644
			}
			if strings.HasPrefix(prefix, "keys/") {
				mode = 0o600
			}
			// #nosec G304 -- destination is a validated staging path under the target root.
			out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
			if _, err := io.CopyN(out, reader, header.Size); err != nil {
				_ = out.Close()
				return fmt.Errorf("extract %s: %w", name, err)
			}
			if err := out.Sync(); err != nil {
				_ = out.Close()
				return fmt.Errorf("sync %s: %w", name, err)
			}
			if err := out.Close(); err != nil {
				return fmt.Errorf("close %s: %w", name, err)
			}
		}
		return nil
	})
}

// cleanEntryName rejects absolute paths, parent traversal and Windows separators before
// any filesystem call. Archives are local files, but restore still treats them as input.
func cleanEntryName(name string) (string, error) {
	if name == "" || strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("invalid archive entry %q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("archive entry escapes the archive root: %q", name)
		}
	}
	clean := path.Clean(name)
	if clean == "." || strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive entry escapes the archive root: %q", name)
	}
	for _, part := range strings.Split(clean, "/") {
		if strings.HasPrefix(part, ".restore-") {
			return "", fmt.Errorf("archive entry uses a reserved restore name: %q", name)
		}
	}
	return clean, nil
}

func entryDestination(name string, staging map[string]string, keyDirs map[string]string) (string, string, bool) {
	for _, prefix := range []string{"data", "configs"} {
		if name == prefix {
			return prefix, staging[prefix], true
		}
		if strings.HasPrefix(name, prefix+"/") {
			return prefix, filepath.Join(staging[prefix], filepath.FromSlash(strings.TrimPrefix(name, prefix+"/"))), true
		}
	}
	for prefix := range keyDirs {
		if name == prefix {
			return prefix, staging[prefix], true
		}
		if strings.HasPrefix(name, prefix+"/") {
			return prefix, filepath.Join(staging[prefix], filepath.FromSlash(strings.TrimPrefix(name, prefix+"/"))), true
		}
	}
	return "", "", false
}

func rollbackDir(target, stamp string) string {
	return filepath.Join(target, ".restore-old-"+stamp)
}

func rollbackDirIfUsed(target, stamp string) (string, bool) {
	dir := rollbackDir(target, stamp)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		_ = os.Remove(dir)
		return "", false
	}
	return dir, true
}

// swapContents replaces every top-level entry in target with the staged ones, keeping the
// previous entries in oldDir. Unrelated operator files are moved to the rollback directory
// too, so a restore produces exactly the archive's contents. A failure restores both sides
// before returning. The returned exchanged flag reports whether any staged entry actually
// moved: an empty stage is a no-op (target untouched, oldDir not created) and callers must
// not record it as swapped, or a later rollback would clear the original contents.
func swapContents(target, staging, oldDir string) (bool, error) {
	staged, err := os.ReadDir(staging)
	if err != nil {
		return false, err
	}
	if len(staged) == 0 {
		return false, nil
	}
	existing, err := os.ReadDir(target)
	if err != nil {
		return false, err
	}
	// #nosec G301 -- rollback directories live inside the data/config mount.
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		return false, err
	}
	var movedOld, movedNew []string
	rollback := func() error {
		var failures []error
		for i := len(movedNew) - 1; i >= 0; i-- {
			name := movedNew[i]
			if err := os.Rename(filepath.Join(target, name), filepath.Join(staging, name)); err != nil {
				failures = append(failures, err)
			}
		}
		for i := len(movedOld) - 1; i >= 0; i-- {
			name := movedOld[i]
			if err := os.Rename(filepath.Join(oldDir, name), filepath.Join(target, name)); err != nil {
				failures = append(failures, err)
			}
		}
		_ = os.Remove(oldDir)
		return errors.Join(failures...)
	}
	// A failed internal rollback means the target may hold a mix of old and
	// new entries; surface it under ErrRollbackFailed so boot paths can refuse
	// to start on mixed data instead of matching error strings.
	failWithRollback := func(err error) error {
		if rollbackErr := rollback(); rollbackErr != nil {
			return fmt.Errorf("%w: %w", ErrRollbackFailed, errors.Join(err, rollbackErr))
		}
		return err
	}
	for _, item := range existing {
		name := item.Name()
		if strings.HasPrefix(name, ".restore-") {
			continue
		}
		if err := os.Rename(filepath.Join(target, name), filepath.Join(oldDir, name)); err != nil {
			return false, failWithRollback(err)
		}
		movedOld = append(movedOld, name)
	}
	for _, item := range staged {
		name := item.Name()
		if err := os.Rename(filepath.Join(staging, name), filepath.Join(target, name)); err != nil {
			return false, failWithRollback(err)
		}
		movedNew = append(movedNew, name)
	}
	return true, nil
}

func mapValues(values map[string]string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

// syncDirectory persists renames and directory entries on the target filesystem.
func syncDirectory(path string) error {
	// #nosec G304 -- path is a configured data/config/key directory.
	handle, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

// chownTree gives restored content to the user that owned the target mount. Managed
// keyrings also get private modes: 0700 directories and 0600 files.
func chownTree(root string, uid, gid int, key bool) error {
	if uid < 0 || gid < 0 {
		return nil
	}
	return filepath.WalkDir(root, func(current string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if key {
			mode := os.FileMode(0o600)
			if item.IsDir() {
				mode = 0o700
			}
			// #nosec G122 -- restore is offline and walks only the tree it just extracted.
			if err := os.Chmod(current, mode); err != nil {
				return err
			}
		}
		// #nosec G122 -- restore is offline and walks only the tree it just extracted.
		return os.Chown(current, uid, gid)
	})
}
