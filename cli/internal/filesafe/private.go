package filesafe

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const privateDirMode = 0o700

// checkPrivateDir verifies that dir is a real directory and not a symlink.
// A missing directory is reported with an error satisfying errors.Is(err, os.ErrNotExist).
func checkPrivateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("private directory unavailable: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: private directory must not be a symlink", ErrPathEscape)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: private directory path is not a directory", ErrPathEscape)
	}
	return nil
}

// lstatPrivateFile inspects dir/name, rejecting symlinks and anything other than a regular file.
// A missing file or directory is reported with an error satisfying errors.Is(err, os.ErrNotExist).
func lstatPrivateFile(dir, name string) (string, os.FileInfo, error) {
	if err := checkPrivateDir(dir); err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, name)
	if err := verifyContainedSingleComponent(dir, path, name); err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return path, nil, fmt.Errorf("private file unavailable: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return path, nil, fmt.Errorf("%w: private file must not be a symlink", ErrPathEscape)
	}
	if !info.Mode().IsRegular() {
		return path, nil, fmt.Errorf("%w: private file is not a regular file", ErrPathEscape)
	}
	return path, info, nil
}

// CreatePrivateDir creates dir if needed and gives it 0700 permissions. A symlink is rejected.
func CreatePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return fmt.Errorf("cannot create private directory: %w", err)
	}
	if err := checkPrivateDir(dir); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, privateDirMode); err != nil {
			return fmt.Errorf("cannot restrict private directory permissions: %w", err)
		}
	}
	return nil
}

// ReplacePrivateFile atomically creates or replaces dir/name with a 0600 file, creating dir (0700)
// if needed. Existing symlinks are rejected, never followed.
func ReplacePrivateFile(dir, name string, data []byte) error {
	if err := CreatePrivateDir(dir); err != nil {
		return err
	}
	path, _, err := lstatPrivateFile(dir, name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return errors.New("failed to generate temporary file name")
	}
	tmpPath := filepath.Join(dir, ".tmp-"+hex.EncodeToString(suffix))
	if err := writeNewPrivateFile(tmpPath, data); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return errors.New("failed to replace private file")
	}
	return nil
}

// ReadPrivateFile reads at most maxBytes from the regular file dir/name without following symlinks.
func ReadPrivateFile(dir, name string, maxBytes int64) ([]byte, error) {
	path, linfo, err := lstatPrivateFile(dir, name)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = f.Close()
	}()
	// Detect the path being swapped between the check and the open.
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("%w: private file changed while opening", ErrPathEscape)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		clear(data)
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		clear(data)
		return nil, ErrInputTooLarge
	}
	return data, nil
}

// RemovePrivateFile deletes the regular file dir/name and reports whether it existed.
func RemovePrivateFile(dir, name string) (bool, error) {
	path, _, err := lstatPrivateFile(dir, name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// WriteTempPrivateFile writes data to a 0600 file called name inside a fresh 0700 temporary
// directory. cleanup removes the directory and is non-nil only on success.
func WriteTempPrivateFile(name string, data []byte) (dir string, cleanup func(), err error) {
	dir, err = os.MkdirTemp("", "secrex-")
	if err != nil {
		return "", nil, errors.New("failed to create temporary directory")
	}
	if err := writeNewPrivateFile(filepath.Join(dir, name), data); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}
