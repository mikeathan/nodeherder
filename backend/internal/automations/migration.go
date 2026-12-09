package automations

import (
	"errors"
	"fmt"
	"node-herder/utils"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LegacyAutomationDir is the pre-106 recipe root, relative to the process
// working directory (the historical CWD-relative behaviour). It survives
// only as the migration source: recipes were copied — never moved — into
// AutomationsDir, so downgrades keep reading the legacy files.
const LegacyAutomationDir = "configs/automations"

// migrationMarkerName records that the one-time legacy copy already ran.
// Its presence (or any existing recipe in the target) disables migration
// forever, so recipes the user later deletes can never resurrect from the
// retained legacy copies.
const migrationMarkerName = ".migrated"

// migrationSentinelName marks a migration that started but did not finish
// (crash, kill -9). Its presence overrides the "target has recipes" check so
// a resumed run copies every legacy recipe again; cached partial copies are
// simply overwritten, and no edits can exist yet on a first boot.
const migrationSentinelName = ".migrating"

// AutomationsDir returns the recipe storage root under DATA_DIR
// (spec 106): the single deployment-gated writable root. Every deployment
// mode (Compose, native, tests) resolves DATA_DIR the same way, replacing
// the old CWD-relative configs/automations path.
func AutomationsDir() string {
	return filepath.Join(utils.GetDataDir(), "automations")
}

// MigrateLegacyAutomations copies legacy recipes into the target directory
// exactly once (spec 106, ADR-001):
//
//   - Marker present, or target already holds any *.json recipe: no-op
//     (already migrated, or the new location is authoritative).
//   - Otherwise every regular legacy *.json file is copied byte-for-byte
//     (temp + rename in the target, mode 0644 like the legacy files), the
//     marker is written last, and the copied count is returned. Legacy
//     files are never modified or deleted.
//   - A mid-copy failure (or a failed marker write) deletes exactly the
//     files this run copied and returns the error, restoring the empty
//     target so the next startup retries the whole migration. Without
//     the rollback, the partial target would read as authoritative
//     (hasJSONFiles) and the remaining recipes would silently vanish.
//
// A missing legacy directory is a no-op (fresh installs, tests). Callers
// log failures loudly but must not block startup on them: the legacy
// files remain as the recovery source.
func MigrateLegacyAutomations(legacyDir, targetDir string) (int, error) {
	if _, err := os.Stat(filepath.Join(targetDir, migrationMarkerName)); err == nil {
		return 0, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("inspect migration marker: %w", err)
	}
	// Always create the target: on a fresh DATA_DIR this stops every
	// engine reload from failing its storage scan until the first save
	// (spec 106). The marker still gates actual copying.
	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		return 0, fmt.Errorf("create automations directory: %w", err)
	}
	resuming := fileExists(filepath.Join(targetDir, migrationSentinelName))
	if hasJSONFiles(targetDir) && !resuming {
		// The target is authoritative (pre-provisioned, restored, or a
		// completed earlier run whose marker was lost). Mark it so legacy
		// files can never resurrect automations the user later deletes
		// (spec 106 AC-04).
		if err := writeMigrationMarker(targetDir); err != nil {
			return 0, fmt.Errorf("write migration marker: %w", err)
		}
		return 0, nil
	}

	legacyFiles, err := listLegacyRecipes(legacyDir)
	if err != nil {
		return 0, err
	}
	if len(legacyFiles) == 0 {
		_ = os.Remove(filepath.Join(targetDir, migrationSentinelName))
		return 0, nil
	}
	if err := os.WriteFile(filepath.Join(targetDir, migrationSentinelName), nil, 0o600); err != nil {
		return 0, fmt.Errorf("write migration sentinel: %w", err)
	}

	copied := make([]string, 0, len(legacyFiles))
	rollback := func() {
		for _, name := range copied {
			_ = os.Remove(filepath.Join(targetDir, name))
		}
		// Also remove a marker/sentinel a failed write may have created:
		// leaving either would gate later boots out of migration (N8).
		_ = os.Remove(filepath.Join(targetDir, migrationMarkerName))
		_ = os.Remove(filepath.Join(targetDir, migrationSentinelName))
	}
	for _, name := range legacyFiles {
		if err := copyRecipe(filepath.Join(legacyDir, name), filepath.Join(targetDir, name)); err != nil {
			rollback()
			return 0, fmt.Errorf("migrate automation %s: %w", name, err)
		}
		copied = append(copied, name)
	}
	if err := writeMigrationMarker(targetDir); err != nil {
		rollback()
		return 0, fmt.Errorf("write migration marker: %w", err)
	}
	// Remove the sentinel only after the marker exists, then make both
	// durable before reporting success; a crash after this point must not
	// leave a "migrated" tree that loses recipes.
	if err := os.Remove(filepath.Join(targetDir, migrationSentinelName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return len(copied), fmt.Errorf("remove migration sentinel: %w", err)
	}
	if err := syncDir(targetDir); err != nil {
		return len(copied), fmt.Errorf("sync automations directory: %w", err)
	}
	return len(copied), nil
}

// syncDir fsyncs a directory so its entries survive a crash (NH-06).
func syncDir(dir string) error {
	// #nosec G304 -- dir is the DataDir-owned automations root, not user input.
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

// hasJSONFiles reports whether the target already holds any recipe file.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasJSONFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
			return true
		}
	}
	return false
}

// listLegacyRecipes returns the sorted regular *.json file names in the
// legacy directory (missing directory = no legacy recipes).
func listLegacyRecipes(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read legacy automations directory: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// copyRecipe copies one file via a target-local temp file + rename, so a
// crash mid-copy can never leave a truncated recipe at the final name.
func copyRecipe(source, destination string) error {
	// #nosec G304 -- both paths are composed from operator-configured
	// recipe roots and a validated *.json base name from ReadDir.
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(destination), ".automation-migrate-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, destination)
}

func writeMigrationMarker(targetDir string) error {
	return os.WriteFile(filepath.Join(targetDir, migrationMarkerName), nil, 0o600)
}
