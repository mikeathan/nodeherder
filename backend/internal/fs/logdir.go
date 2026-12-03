package fs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// LogNamePrefix is the display prefix of log names on the wire. Clients have always received
// and sent names such as "logs/nodeherder.log"; the prefix is a label, not a filesystem path,
// so it stays the same when LOGS_DIR points elsewhere.
const LogNamePrefix = "logs/"

// ErrInvalidLogName reports a log name that is not a single file name with the log extension.
var ErrInvalidLogName = errors.New("invalid log file name")

// LogBaseName validates a client-supplied log name and returns its bare file name. Accepted
// forms are "<file><ext>" and "logs/<file><ext>"; anything with another directory, "..", an
// absolute path, a backslash or a different extension returns ErrInvalidLogName.
func LogBaseName(name string, extension string) (string, error) {
	base := strings.TrimPrefix(name, LogNamePrefix)
	if base == "" || base != path.Base(base) || strings.ContainsAny(base, "/\\") ||
		base == "." || base == ".." || filepath.IsAbs(name) || filepath.Ext(base) != extension {
		return "", ErrInvalidLogName
	}
	return base, nil
}

// LogDirectory implements FileSystem for exactly one directory of log files. Every operation
// opens the directory with os.OpenRoot, so names are resolved by the OS inside that directory:
// "..", absolute paths and symlinks that leave it fail even if validation were bypassed. It
// keeps no cache, so a deleted or rotated file is reflected by the next call.
type LogDirectory struct {
	dir       string
	extension string
}

// NewLogDirectory serves files with extension from dir (normally utils.GetLogsDir()).
func NewLogDirectory(dir string, extension string) *LogDirectory {
	return &LogDirectory{dir: dir, extension: extension}
}

func (d *LogDirectory) withRoot(fn func(root *os.Root) error) error {
	root, err := os.OpenRoot(d.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fn(root)
}

func (d *LogDirectory) base(name string) (string, error) {
	return LogBaseName(name, d.extension)
}

// ListFiles lists every log file in the directory as "logs/<file>"; path is ignored.
func (d *LogDirectory) ListFiles(string) ([]string, error) {
	return d.ListFilesWithExtension("", d.extension)
}

// ListFilesWithExtension lists regular files in the directory (not subdirectories) whose
// extension matches, sorted by name and returned as "logs/<file>"; path is ignored because
// the directory is fixed at construction.
func (d *LogDirectory) ListFilesWithExtension(_ string, extension string) ([]string, error) {
	var files []string
	err := d.withRoot(func(root *os.Root) error {
		dir, err := root.Open(".")
		if err != nil {
			return err
		}
		defer dir.Close()
		entries, err := dir.ReadDir(-1)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() && filepath.Ext(entry.Name()) == extension {
				files = append(files, LogNamePrefix+entry.Name())
			}
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

// Load reads one log file.
func (d *LogDirectory) Load(name string) ([]byte, error) {
	base, err := d.base(name)
	if err != nil {
		return nil, err
	}
	var data []byte
	err = d.withRoot(func(root *os.Root) error {
		file, err := root.Open(base)
		if err != nil {
			return err
		}
		defer file.Close()
		data, err = io.ReadAll(file)
		return err
	})
	return data, err
}

// Stat returns metadata for one log file without following a symlink out of the directory.
func (d *LogDirectory) Stat(name string) (os.FileInfo, error) {
	base, err := d.base(name)
	if err != nil {
		return nil, err
	}
	var info os.FileInfo
	err = d.withRoot(func(root *os.Root) error {
		info, err = root.Stat(base)
		return err
	})
	return info, err
}

// Delete removes one log file. Directories are never removed.
func (d *LogDirectory) Delete(name string) error {
	base, err := d.base(name)
	if err != nil {
		return err
	}
	return d.withRoot(func(root *os.Root) error {
		info, err := root.Lstat(base)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", base)
		}
		return root.Remove(base)
	})
}
