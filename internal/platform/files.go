package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// Readlink returns the target of a symbolic link.
func (System) Readlink(path string) (string, bool) {
	target, err := os.Readlink(path)
	return target, err == nil
}

// IsFile reports whether path exists and is not a directory, without following
// a final link.
func (System) IsFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && !info.IsDir()
}

// Write saves data to path, creating its directory. Readers never see a
// partially written file.
func (System) Write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("replace: %w", err)
	}
	return nil
}
