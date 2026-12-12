package main

import (
	"errors"
	"fmt"
	"io"
	"node-herder/internal/backup"
	"node-herder/internal/deviceproviders"
	"node-herder/internal/storage/compaction"
	"node-herder/utils"
	"os"
	"path/filepath"
	"time"
)

// configRoot is the JSON configuration directory read from the working directory, which
// is /backend in the container. CONFIGS_DIR is an escape hatch for native installs.
func configRoot() string {
	if dir := os.Getenv("CONFIGS_DIR"); dir != "" {
		return dir
	}
	return "configs"
}

// managedKeyDirs maps archive prefixes to the managed key directories used by the
// running configuration. An explicit keyring file overrides the managed directory,
// so the platform must not archive or rewrite a directory that configuration does
// not use. The native device-provider default is included so --include-keys can
// archive it; its own subdirectory keeps it separate from the integration keyring.
func managedKeyDirs() (map[string]string, error) {
	dirs := map[string]string{}
	if os.Getenv("INTEGRATION_KEYRING_FILE") == "" {
		if dir := os.Getenv("INTEGRATION_KEYRING_DIR"); dir != "" {
			dirs[backup.KeyIntegrationPrefix] = dir
		}
	}
	if os.Getenv("DEVICE_PROVIDER_KEYRING_FILE") == "" {
		if dir := os.Getenv("DEVICE_PROVIDER_KEYRING_DIR"); dir != "" {
			dirs[backup.KeyDeviceProviderPrefix] = dir
		} else {
			dir, err := deviceproviders.DefaultDeviceProviderKeyringDir()
			if err != nil {
				return nil, err
			}
			dirs[backup.KeyDeviceProviderPrefix] = dir
		}
	}
	return dirs, nil
}

// backupKeyDirs completes the one-time legacy migration for the default keyring and
// omits a default that does not exist yet, so --include-keys still works on a fresh
// install. Explicitly configured directories stay strict: a missing one is a
// misconfiguration, not an empty key set.
func backupKeyDirs() (map[string]string, error) {
	dirs, err := managedKeyDirs()
	if err != nil {
		return nil, err
	}
	if os.Getenv("DEVICE_PROVIDER_KEYRING_FILE") != "" || os.Getenv("DEVICE_PROVIDER_KEYRING_DIR") != "" {
		return dirs, nil
	}
	dir, err := deviceproviders.PrepareDefaultDeviceProviderKeyring()
	if err != nil {
		return nil, err
	}
	dirs[backup.KeyDeviceProviderPrefix] = dir
	if _, err := os.Stat(filepath.Join(dir, "device-provider-keyring.json")); errors.Is(err, os.ErrNotExist) {
		delete(dirs, backup.KeyDeviceProviderPrefix)
	}
	return dirs, nil
}

// runBackup writes one offline archive. The manager stops the backend first; the backup
// package verifies that no database remains locked before copying.
func runBackup(path, version string, includeKeys bool) int {
	if path == "" {
		utils.LogError("backup path is required")
		return 2
	}
	if _, err := os.Stat(path); err == nil {
		utils.LogErrorf("refusing to overwrite existing backup %s", path)
		return 2
	} else if !errors.Is(err, os.ErrNotExist) {
		utils.LogErrorf("inspect backup path: %v", err)
		return 1
	}
	keyDirs := map[string]string{}
	if includeKeys {
		var err error
		keyDirs, err = backupKeyDirs()
		if err != nil {
			utils.LogErrorf("resolve managed keyring directories: %v", err)
			return 1
		}
		if len(keyDirs) == 0 {
			utils.LogWarn("No managed keyring directories are configured; the archive excludes keys.")
		}
		if os.Getenv("INTEGRATION_KEYRING_FILE") != "" || os.Getenv("DEVICE_PROVIDER_KEYRING_FILE") != "" {
			utils.LogWarn("External keyring file override is set; those keys are operator-owned and were not archived.")
		}
	}
	archive, err := backup.Offline(version, utils.GetDataDir(), configRoot(), keyDirs)
	if err != nil {
		utils.LogErrorf("prepare backup: %v", err)
		return 1
	}
	defer archive.Close()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		utils.LogErrorf("create backup directory: %v", err)
		return 1
	}
	temp, err := os.CreateTemp(dir, ".backup-*.tar.gz")
	if err != nil {
		utils.LogErrorf("create backup file: %v", err)
		return 1
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		utils.LogErrorf("secure backup file: %v", err)
		return 1
	}
	if err := archive.StreamTo(temp); err != nil {
		cleanup()
		utils.LogErrorf("write backup: %v", err)
		return 1
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		utils.LogErrorf("sync backup: %v", err)
		return 1
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		utils.LogErrorf("close backup: %v", err)
		return 1
	}
	if err := os.Rename(tempName, path); err != nil {
		_ = os.Remove(tempName)
		utils.LogErrorf("publish backup: %v", err)
		return 1
	}
	if err := syncDirectory(dir); err != nil {
		utils.LogErrorf("sync backup directory: %v", err)
		return 1
	}
	utils.LogInfof("Backup written to %s", path)
	return 0
}

// syncDirectory persists a rename or file creation on the destination filesystem.
func syncDirectory(dir string) error {
	// #nosec G304 -- dir is the backup destination supplied by the operator.
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

// restoreOptions builds the restore roots shared by the offline CLI restore
// and the staged boot restore (spec 103), so both replace identical trees.
func restoreOptions() (backup.RestoreOptions, error) {
	keyDirs, err := managedKeyDirs()
	if err != nil {
		return backup.RestoreOptions{}, err
	}
	return backup.RestoreOptions{
		DataDir:    utils.GetDataDir(),
		ConfigRoot: configRoot(),
		KeyDirs:    keyDirs,
	}, nil
}

// preserveStagedRestore copies a browser-staged restore archive (spec 103)
// out of DATA_DIR so a CLI restore's data swap — which moves the whole
// backups/ tree into the rollback dir — cannot silently destroy it (spec 103
// AC-13 precedence). It returns the copy path and whether a staged file
// existed; the caller moves it back afterwards and removes the copy.
func preserveStagedRestore() (string, bool, error) {
	stagedPath := backup.StagedRestorePath(utils.GetDataDir())
	// #nosec G304 -- stagedPath is a fixed name under the configured DATA_DIR.
	source, err := os.Open(stagedPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	defer func() { _ = source.Close() }()

	copyFile, err := os.CreateTemp("", "nodeherder-staged-preserve-*")
	if err != nil {
		return "", false, err
	}
	copyPath := copyFile.Name()
	cleanup := func() {
		_ = copyFile.Close()
		_ = os.Remove(copyPath)
	}
	if err := copyFile.Chmod(0o600); err != nil {
		cleanup()
		return "", false, err
	}
	if _, err := io.Copy(copyFile, source); err != nil {
		cleanup()
		return "", false, err
	}
	if err := copyFile.Sync(); err != nil {
		cleanup()
		return "", false, err
	}
	if err := copyFile.Close(); err != nil {
		_ = os.Remove(copyPath)
		return "", false, err
	}
	return copyPath, true, nil
}

// restorePreservedStaged moves the preserved staged copy back to its boot
// path, recreating the backups directory the CLI restore swapped away.
func restorePreservedStaged(copyPath string) error {
	dataDir := utils.GetDataDir()
	if err := os.MkdirAll(backup.BackupsDir(dataDir), 0o750); err != nil {
		return err
	}
	return moveFile(copyPath, backup.StagedRestorePath(dataDir))
}

// moveFile renames src to dst, falling back to copy+rename when they live on
// different filesystems (the preserve copy sits in the OS temp dir).
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// #nosec G304 -- src is the preserved staged copy path created by preserveStagedRestore.
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".staged-move-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := io.Copy(tmp, source); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	// The destination is in place; failing to remove the source copy is
	// harmless litter, not a move failure.
	if err := os.Remove(src); err != nil {
		utils.LogWarnf("remove preserved staged copy %s after move: %v", src, err)
	}
	return nil
}

// samePath reports whether two filesystem paths resolve to the same location.
func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if resolvedA, err := filepath.EvalSymlinks(absA); err == nil {
		absA = resolvedA
	}
	if resolvedB, err := filepath.EvalSymlinks(absB); err == nil {
		absB = resolvedB
	}
	return absA == absB
}

// runRestore validates and swaps an archive into the stopped backend's directories.
func runRestore(path string) int {
	if path == "" {
		utils.LogError("restore archive path is required")
		return 2
	}
	// Preserve any browser-staged restore across the swap (AC-13): the CLI
	// restore takes precedence for this boot, the staged file applies at the
	// next server start. Aborting before Restore keeps data untouched when the
	// preservation copy cannot be made. Restoring the staged file itself via
	// CLI applies it now and must not re-apply it at the next boot.
	hadStaged := false
	preservedPath := ""
	keepPreserved := false
	if samePath(path, backup.StagedRestorePath(utils.GetDataDir())) {
		utils.LogInfof("CLI restore targets the staged archive itself; it will not be staged again for the next boot.")
	} else {
		var err error
		preservedPath, hadStaged, err = preserveStagedRestore()
		if err != nil {
			utils.LogErrorf("preserve staged restore before CLI restore: %v", err)
			return 1
		}
		if hadStaged {
			defer func() {
				if !keepPreserved {
					_ = os.Remove(preservedPath)
				}
			}()
		}
	}
	options, err := restoreOptions()
	if err != nil {
		utils.LogErrorf("resolve restore directories: %v", err)
		return 1
	}
	result, err := backup.Restore(path, options)
	if hadStaged {
		if restoreErr := restorePreservedStaged(preservedPath); restoreErr != nil {
			keepPreserved = true
			utils.LogErrorf("restore staged archive after CLI restore failed: %v (preserved copy kept at %s)", restoreErr, preservedPath)
		} else {
			_ = os.Remove(preservedPath)
		}
	}
	if err != nil {
		utils.LogErrorf("restore failed: %v", err)
		logRestoreRollback(result)
		return 1
	}
	logRestoreRollback(result)
	if result.KeysRestored {
		utils.LogInfo("Managed keyrings restored from the archive.")
	}
	utils.LogInfof("Restored %s", path)
	if _, err := os.Stat(backup.StagedRestorePath(utils.GetDataDir())); err == nil {
		utils.LogWarn("A staged browser restore is still pending and will apply at the next server start.")
	}
	return 0
}

// applyStagedRestore applies a browser-staged restore archive (spec 103) before
// any database is opened, through the same Restore path as the offline CLI. A
// failed restore (rolled back cleanly) quarantines the staged file as
// staged-restore.failed-<timestamp>.tar.gz and startup continues on existing
// data. It reports fatal=true only when rollback itself failed
// (backup.ErrRollbackFailed): main then exits before serving mixed data, after
// the rollback locations above have been logged for manual repair. The offline
// -restore mode runs instead of the server and takes precedence for that boot;
// the staged file remains for the next server start.
func applyStagedRestore() (fatal bool) {
	dataDir := utils.GetDataDir()
	stagedPath := backup.StagedRestorePath(dataDir)
	if _, err := os.Stat(stagedPath); err != nil {
		return false
	}
	utils.LogInfof("Applying staged restore from %s", stagedPath)
	options, err := restoreOptions()
	if err != nil {
		utils.LogErrorf("resolve restore directories: %v", err)
		return false
	}
	result, err := backup.Restore(stagedPath, options)
	logRestoreRollback(result)
	if errors.Is(err, backup.ErrRollbackFailed) {
		utils.LogErrorf("Staged restore failed and rollback failed: %v. Refusing to start on partially restored data; repair manually from the .restore-old-* directories, then remove or replace %s.", err, stagedPath)
		return true
	}
	if err != nil {
		failedPath := filepath.Join(backup.BackupsDir(dataDir),
			backup.StagedRestoreFailedPrefix+time.Now().UTC().Format("20060102T150405.000000000")+".tar.gz")
		if renameErr := os.Rename(stagedPath, failedPath); renameErr != nil {
			utils.LogErrorf("staged restore failed: %v (quarantine rename also failed: %v)", err, renameErr)
			return false
		}
		utils.LogErrorf("Staged restore failed: %v. Archive quarantined at %s; starting with existing data.", err, failedPath)
		return false
	}
	// A successful swap moves the whole backups directory into the rollback
	// tree, so the staged path may already be gone; absence is success here.
	if _, err := os.Stat(stagedPath); err == nil {
		if removeErr := os.Remove(stagedPath); removeErr != nil {
			utils.LogWarnf("remove applied staged restore: %v", removeErr)
		}
	}
	utils.LogInfof("Staged restore applied; previous contents are kept in the rollback directories above.")
	return false
}

// logRestoreRollback reports kept directories even when a later swap or ownership step
// failed, so the operator knows where the previous household state is.
func logRestoreRollback(result backup.RestoreResult) {
	if result.DataRollback != "" {
		utils.LogInfof("Previous data kept at %s", result.DataRollback)
	}
	if result.ConfigRollback != "" {
		utils.LogInfof("Previous configuration kept at %s", result.ConfigRollback)
	}
	for prefix, dir := range result.KeyRollbacks {
		utils.LogInfof("Previous %s keys kept at %s", prefix, dir)
	}
}

// runCompact rewrites every bbolt database in the data directory. It requires the backend
// to be stopped and reports each file's before/after size.
func runCompact() int {
	results, err := compaction.Directory(utils.GetDataDir())
	var before, after int64
	for _, result := range results {
		before += result.Before
		after += result.After
		utils.LogInfof("Compacted %s: %d -> %d bytes", result.Path, result.Before, result.After)
	}
	if err != nil {
		utils.LogErrorf("compact databases: %v", err)
		return 1
	}
	if len(results) == 0 {
		utils.LogInfo("No databases found to compact.")
		return 0
	}
	utils.LogInfof("Compaction complete: %d -> %d bytes (%d freed)", before, after, before-after)
	return 0
}

// maintenanceMode reports the requested one-shot, or "" for the server.
func maintenanceMode(args *cmdArgs) string {
	modes := 0
	for _, set := range []bool{args.compact, args.backupPath != "", args.restorePath != ""} {
		if set {
			modes++
		}
	}
	if modes > 1 {
		fmt.Fprintln(os.Stderr, "choose only one of -compact, -backup or -restore")
		os.Exit(2)
	}
	if args.includeKeys && args.backupPath == "" {
		fmt.Fprintln(os.Stderr, "-include-keys applies only to -backup")
		os.Exit(2)
	}
	switch {
	case args.compact:
		return "compact"
	case args.backupPath != "":
		return "backup"
	case args.restorePath != "":
		return "restore"
	default:
		return ""
	}
}
