package filesafe

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	maxExtensionBytes = 20
	maxNameAttempts   = 10000
	fallbackFileName  = "file"
)

// CheckOutputDir verifies that dir is an existing directory and not a symlink, and returns its
// absolute path.
func CheckOutputDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, 0) {
		return "", fmt.Errorf("%w: invalid directory path", ErrPathEscape)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("%w: cannot resolve directory", ErrPathEscape)
	}
	info, err := os.Lstat(absDir)
	if err != nil {
		return "", fmt.Errorf("directory unavailable: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: directory must not be a symlink", ErrPathEscape)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: path is not a directory", ErrPathEscape)
	}
	return absDir, nil
}

// ProbeDir verifies that files can be written in dir by creating and removing one.
func ProbeDir(dir string) error {
	absDir, err := CheckOutputDir(dir)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(absDir, ".secrex-check-*")
	if err != nil {
		return err
	}
	_, writeErr := f.Write([]byte{0})
	closeErr := f.Close()
	_ = os.Remove(f.Name())
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// ProbeOutputFiles verifies that every non-empty path can be created, by creating all of them and
// then removing them. Creating them together also reveals two paths that lead to the same file.
func ProbeOutputFiles(paths ...string) error {
	var created []string
	defer func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}()
	for _, path := range paths {
		if path == "" {
			continue
		}
		absPath, err := ValidatePrivateOutputPath(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := writeNewPrivateFile(absPath, []byte{0}); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		created = append(created, absPath)
	}
	return nil
}

// WriteUnique writes data to a new 0600 file in dir and returns its path. The file is called rawName
// if that is safe and free. Otherwise the name is made safe, and a number is added if it is taken.
// Existing files and symlinks are never overwritten or followed, and the file system itself decides
// what counts as taken, which covers case-insensitive and Unicode-normalizing systems.
func WriteUnique(dir, rawName string, data []byte) (string, error) {
	absDir, err := CheckOutputDir(dir)
	if err != nil {
		return "", err
	}
	name := safeFileName(rawName)
	path, err := writeFirstFree(absDir, name, data)
	if err == nil {
		return path, nil
	}
	// This file system may not accept the name, so try a plain one before giving up.
	_, ext := splitExtension(name)
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			ext = ""
			break
		}
	}
	return writeFirstFree(absDir, fallbackFileName+ext, data)
}

func writeFirstFree(absDir, name string, data []byte) (string, error) {
	stem, ext := splitExtension(name)
	for n := 1; n <= maxNameAttempts; n++ {
		candidate := name
		if n > 1 {
			tail := fmt.Sprintf(" (%d)%s", n, ext)
			candidate = truncateName(stem, tail) + tail
		}
		if _, err := ValidateAttachmentName(candidate); err != nil {
			return "", err
		}
		path := filepath.Join(absDir, candidate)
		if err := verifyContainedSingleComponent(absDir, path, candidate); err != nil {
			return "", err
		}
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", errors.New("cannot use this file name here")
		}
		err := writeNewPrivateFile(path, data)
		if errors.Is(err, ErrFileExists) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("%w: too many files with this name", ErrFileExists)
}

// safeFileName returns raw unchanged if it passes ValidateAttachmentName, or else a name that does.
func safeFileName(raw string) string {
	if _, err := ValidateAttachmentName(raw); err == nil {
		return raw
	}
	var b strings.Builder
	for _, r := range raw {
		if isUnsafeNameRune(r) || r == utf8.RuneError {
			r = '_'
		}
		b.WriteRune(r)
	}
	name := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if isReservedName(name) {
		name = "_" + name
	}
	stem, ext := splitExtension(name)
	name = strings.TrimRight(truncateName(stem, ext)+ext, ". ")
	if _, err := ValidateAttachmentName(name); err != nil {
		return fallbackFileName
	}
	return name
}

// splitExtension splits off a short extension. A leading dot does not start an extension.
func splitExtension(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	if ext == name || len(ext) > maxExtensionBytes {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// truncateName shortens stem so that stem followed by tail stays within the file name limits.
func truncateName(stem, tail string) string {
	chars := maxAttachmentNameChars - utf16Len(tail)
	size := maxAttachmentNameBytes - len(tail)
	for i, r := range stem {
		chars -= utf16Len(string(r))
		if chars < 0 || i+utf8.RuneLen(r) > size {
			return stem[:i]
		}
	}
	return stem
}
