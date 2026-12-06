package main

import (
	"errors"
	"fmt"
	"node-herder/internal/backup"
	"node-herder/internal/storage/compaction"
	"node-herder/utils"
	"os"
	"path/filepath"
)

// configRoot is the JSON configuration directory read from the working directory, which
// is /backend in the container. CONFIGS_DIR is an escape hatch for native installs.
func configRoot() string {
	if dir := os.Getenv("CONFIGS_DIR"); dir != "" {
		return dir
	}
	return "configs"
}

// managedKeyDirs maps archive prefixes to the managed Docker key volumes. An explicit
// keyring file overrides the managed directory, so the platform must not archive or
// rewrite a directory that the running configuration does not use.
func managedKeyDirs() map[string]string {
	dirs := map[string]string{}
	if os.Getenv("INTEGRATION_KEYRING_FILE") == "" {
		if dir := os.Getenv("INTEGRATION_KEYRING_DIR"); dir != "" {
			dirs[backup.KeyIntegrationPrefix] = dir
		}
	}
	if os.Getenv("DEVICE_PROVIDER_KEYRING_FILE") == "" {
		if dir := os.Getenv("DEVICE_PROVIDER_KEYRING_DIR"); dir != "" {
			dirs[backup.KeyDeviceProviderPrefix] = dir
		}
	}
	return dirs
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
		keyDirs = managedKeyDirs()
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

// runRestore validates and swaps an archive into the stopped backend's directories.
func runRestore(path string) int {
	if path == "" {
		utils.LogError("restore archive path is required")
		return 2
	}
	result, err := backup.Restore(path, backup.RestoreOptions{
		DataDir:    utils.GetDataDir(),
		ConfigRoot: configRoot(),
		KeyDirs:    managedKeyDirs(),
	})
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
	return 0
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
