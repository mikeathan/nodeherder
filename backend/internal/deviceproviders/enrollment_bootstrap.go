package deviceproviders

// This file resolves the dedicated provider keyring and opens enrollment storage.
// It fails closed when an existing database has no matching key and never
// generates replacement keys for existing data.
import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"node-herder/repository"
)

// maxLegacyKeyringBytes bounds the one-time migration source; a keyring is a small
// JSON object and a larger file is not a valid keyring.
const maxLegacyKeyringBytes = 16 << 10

// DefaultDeviceProviderKeyringDir returns the managed key directory used when
// neither keyring environment variable is set. It is a dedicated subdirectory so
// a managed backup can archive this keyring without the integration keyring that
// shares the parent NodeHerder directory.
func DefaultDeviceProviderKeyringDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(base, "nodeherder", "device-provider"), nil
}

// PrepareDefaultDeviceProviderKeyring resolves the default key directory and
// completes the one-time legacy migration before the keyring is opened or backed
// up. Callers get a directory that already contains the authoritative key, if one
// existed at either location.
func PrepareDefaultDeviceProviderKeyring() (string, error) {
	directory, err := DefaultDeviceProviderKeyringDir()
	if err != nil {
		return "", err
	}
	if err := migrateLegacyDeviceProviderKeyring(directory); err != nil {
		return "", err
	}
	return directory, nil
}

// migrateLegacyDeviceProviderKeyring copies a pre-2026-12 keyring from the shared
// NodeHerder directory into the dedicated device-provider directory. Publication
// is no-clobber: an existing new-location key always wins, including a concurrent
// creator. The legacy file stays if publication fails, so no startup loses the key.
func migrateLegacyDeviceProviderKeyring(directory string) error {
	newPath := filepath.Join(directory, "device-provider-keyring.json")
	if _, err := os.Lstat(newPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	legacyPath := filepath.Join(filepath.Dir(directory), "device-provider-keyring.json")
	info, err := os.Lstat(legacyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect legacy device-provider keyring: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxLegacyKeyringBytes {
		return errors.New("legacy device-provider keyring is not a bounded regular file")
	}
	// #nosec G304 -- legacyPath is derived from the configured user config directory.
	file, err := os.Open(legacyPath)
	if err != nil {
		return fmt.Errorf("read legacy device-provider keyring: %w", err)
	}
	content, err := io.ReadAll(io.LimitReader(file, maxLegacyKeyringBytes+1))
	_ = file.Close()
	if err != nil {
		return fmt.Errorf("read legacy device-provider keyring: %w", err)
	}
	if len(content) > maxLegacyKeyringBytes {
		return errors.New("legacy device-provider keyring exceeds the size limit")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create device-provider key directory: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".device-provider-keyring-*")
	if err != nil {
		return fmt.Errorf("create device-provider keyring: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if _, err := temp.Write(content); err != nil {
		cleanup()
		return fmt.Errorf("write device-provider keyring: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync device-provider keyring: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("close device-provider keyring: %w", err)
	}
	if err := os.Link(tempPath, newPath); err != nil {
		_ = os.Remove(tempPath)
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return fmt.Errorf("publish device-provider keyring: %w", err)
	}
	_ = os.Remove(tempPath)
	// Persist the new directory entry before dropping the only other copy of the key.
	if err := syncKeyDirectory(directory); err != nil {
		return fmt.Errorf("sync device-provider key directory: %w", err)
	}
	// The new key is authoritative; a leftover legacy copy is harmless and must not
	// disable providers when the filesystem refuses the unlink.
	_ = os.Remove(legacyPath)
	return nil
}

// syncKeyDirectory persists a created or removed directory entry.
func syncKeyDirectory(directory string) error {
	// #nosec G304 -- directory is the configured private key directory.
	handle, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

// OpenConfiguredEnrollments opens persistent provider storage using a separate
// configured keyring. Managed keys are created only if the database is absent;
// missing keys for existing databases fail closed. The caller owns the result.
func OpenConfiguredEnrollments(dataDirectory string) (*EnrollmentRepository, error) {
	if dataDirectory == "" {
		return nil, errors.New("device data directory is required")
	}
	var keys repository.IntegrationKeyring
	var err error
	if path := os.Getenv("DEVICE_PROVIDER_KEYRING_FILE"); path != "" {
		keys, err = repository.ReadIntegrationKeyring(path)
	} else {
		directory := os.Getenv("DEVICE_PROVIDER_KEYRING_DIR")
		if directory != "" && !filepath.IsAbs(directory) {
			return nil, errors.New("device key directory must be absolute")
		}
		if directory == "" {
			directory, err = PrepareDefaultDeviceProviderKeyring()
			if err != nil {
				return nil, err
			}
		}
		keys, err = repository.LoadOrCreateIntegrationKeyring(filepath.Join(directory, "device-provider-keyring.json"), filepath.Join(dataDirectory, "device-providers", "integrations.db"))
	}
	if err != nil {
		return nil, err
	}
	return OpenEnrollments(dataDirectory, keys)
}
