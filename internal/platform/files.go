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

// ReadFile returns the content of a file.
func (System) ReadFile(path string) ([]byte, error) {
	//nolint:gosec // Every path is one the user or the configuration named.
	return os.ReadFile(path)
}

// Documents lists the observation documents of a directory, oldest first.
func (System) Documents(dir string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	return paths, nil
}

// Remove deletes one file.
func (System) Remove(path string) error { return os.Remove(path) }

// Append adds text to the end of a file, creating it.
func (System) Append(path, text string) (err error) {
	//nolint:gosec // The path is the output file the workflow provides.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = f.WriteString(text)
	return err
}
