package filesafe

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	maxAttachmentNameChars = 180
	maxAttachmentNameBytes = 255
	privateFileMode        = 0o600
)

var (
	// ErrUnsafeAttachmentName indicates a decrypted attachment filename violates path-safety rules.
	ErrUnsafeAttachmentName = errors.New("unsafe attachment filename")
	// ErrPathEscape indicates a resolved destination escapes its target directory or traverses a symlink.
	ErrPathEscape = errors.New("destination path escapes target directory")
	// ErrFileExists indicates the destination file or symlink already exists and will not be overwritten.
	ErrFileExists = errors.New("destination file already exists")
	// ErrInputTooLarge indicates a local input file or stdin stream exceeded the allowed byte cap.
	ErrInputTooLarge = errors.New("input exceeds maximum allowed size")
)

var reservedDeviceNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {}, "CONIN$": {}, "CONOUT$": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
	"COM¹": {}, "COM²": {}, "COM³": {}, "LPT¹": {}, "LPT²": {}, "LPT³": {},
}

func isUnsafeNameRune(r rune) bool {
	if r == '/' || r == '\\' || r == ':' || r == 0 {
		return true
	}
	if (r >= 0x00 && r <= 0x1f) || (r >= 0x7f && r <= 0x9f) {
		return true
	}
	if (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
		return true
	}
	switch r {
	case '<', '>', '"', '|', '?', '*':
		return true
	}
	return false
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func isReservedName(name string) bool {
	stem := name
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	_, reserved := reservedDeviceNames[stem]
	return reserved
}

// ValidateAttachmentName strictly validates a decrypted attachment filename before disk write.
// It rejects empty names, path separators, drive colons, NUL/control/bidi characters,
// Windows-illegal characters, ".", "..", leading/trailing spaces or trailing dots,
// oversized names, and cross-platform reserved device names.
func ValidateAttachmentName(name string) (string, error) {
	if name == "" || !utf8.ValidString(name) {
		return "", fmt.Errorf("%w: empty or invalid UTF-8 name", ErrUnsafeAttachmentName)
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("%w: dot segments are forbidden", ErrUnsafeAttachmentName)
	}
	if strings.TrimSpace(name) != name {
		return "", fmt.Errorf("%w: leading or trailing whitespace is forbidden", ErrUnsafeAttachmentName)
	}
	if strings.HasSuffix(name, ".") {
		return "", fmt.Errorf("%w: trailing dot is forbidden", ErrUnsafeAttachmentName)
	}
	if len(name) > maxAttachmentNameBytes || utf16Len(name) > maxAttachmentNameChars {
		return "", fmt.Errorf("%w: filename exceeds length limit", ErrUnsafeAttachmentName)
	}
	for _, r := range name {
		if isUnsafeNameRune(r) {
			return "", fmt.Errorf("%w: filename contains forbidden characters", ErrUnsafeAttachmentName)
		}
	}
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" || filepath.Base(name) != name {
		return "", fmt.Errorf("%w: filename must be a single base path component", ErrUnsafeAttachmentName)
	}
	if isReservedName(name) {
		return "", fmt.Errorf("%w: filename uses a reserved device name", ErrUnsafeAttachmentName)
	}
	return name, nil
}

// CheckPathSegment verifies that one part of a path can be used as a file name on every platform. Unlike
// ValidateAttachmentName, it is applied to names that must be kept exactly as they are.
func CheckPathSegment(name string) error {
	switch {
	case name == "" || name == "." || name == "..":
		return errors.New(`a part of the path is empty, ".", or ".."`)
	case !utf8.ValidString(name):
		return errors.New("the name is not valid UTF-8")
	case len(name) > maxAttachmentNameBytes:
		return fmt.Errorf("the name is longer than %d bytes", maxAttachmentNameBytes)
	case strings.ContainsFunc(name, isUnsafeNameRune):
		return errors.New(`the name contains a control or direction character, or one of \ : < > " | ? *`)
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		return errors.New("the name ends with a dot or space")
	case isReservedName(name):
		return errors.New("the name is reserved by Windows")
	}
	return nil
}

func verifyContainedSingleComponent(baseDir, targetPath, expectedName string) error {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return fmt.Errorf("%w: cannot compute relative path", ErrPathEscape)
	}
	if rel != expectedName || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
		strings.ContainsAny(rel, `/\`) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: target path escapes base directory", ErrPathEscape)
	}
	return nil
}

func writeNewPrivateFile(absPath string, data []byte) error {
	f, err := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateFileMode)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%w: refusing to overwrite existing path", ErrFileExists)
		}
		return errors.New("failed to create private output file")
	}

	writeErr := writeAll(f, data)
	var syncErr error
	if writeErr == nil {
		syncErr = f.Sync()
	}
	closeErr := f.Close()

	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(absPath)
		return errors.New("failed to write private output file")
	}
	return nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// ValidatePrivateOutputPath verifies that path is a safe non-existent target inside a real non-symlink parent directory.
func ValidatePrivateOutputPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("%w: invalid output file path", ErrPathEscape)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: cannot resolve output path", ErrPathEscape)
	}
	base := filepath.Base(absPath)
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return "", fmt.Errorf("%w: invalid output filename", ErrPathEscape)
	}
	parent := filepath.Dir(absPath)
	pinfo, err := os.Lstat(parent)
	if err != nil {
		return "", fmt.Errorf("output parent directory unavailable: %w", err)
	}
	if pinfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: output parent directory must not be a symlink", ErrPathEscape)
	}
	if !pinfo.IsDir() {
		return "", fmt.Errorf("%w: output parent is not a directory", ErrPathEscape)
	}
	if err := verifyContainedSingleComponent(parent, absPath, base); err != nil {
		return "", err
	}
	if _, statErr := os.Lstat(absPath); statErr == nil {
		return "", fmt.Errorf("%w: output file already exists", ErrFileExists)
	} else if !os.IsNotExist(statErr) {
		return "", fmt.Errorf("cannot inspect output file: %w", statErr)
	}
	return absPath, nil
}

// WritePrivateFile writes data to a new file with 0600 permissions using O_CREATE|O_EXCL|O_WRONLY.
func WritePrivateFile(path string, data []byte) error {
	absPath, err := ValidatePrivateOutputPath(path)
	if err != nil {
		return err
	}
	return writeNewPrivateFile(absPath, data)
}

// CreatePrivateFile is WritePrivateFile that first creates a missing parent directory, with 0700 permissions.
// It returns the absolute path of the file.
func CreatePrivateFile(path string, data []byte) (string, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("%w: invalid output file path", ErrPathEscape)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: cannot resolve output path", ErrPathEscape)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), privateDirMode); err != nil {
		return "", fmt.Errorf("cannot create the folder of the output file: %w", err)
	}
	return absPath, WritePrivateFile(absPath, data)
}

// ReadLimitedInput reads at most maxBytes from path (or stdin when path == "-").
func ReadLimitedInput(path string, stdin io.Reader, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return nil, errors.New("invalid input file path")
	}
	if maxBytes < 0 {
		return nil, errors.New("invalid input size limit")
	}

	var r io.Reader
	if path == "-" {
		if stdin == nil {
			return nil, errors.New("stdin is unavailable")
		}
		r = stdin
	} else {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, errors.New("input path is a directory")
		}
		if info.Size() > maxBytes {
			return nil, ErrInputTooLarge
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer func() {
			_ = f.Close()
		}()
		r = f
	}

	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		clear(data)
		return nil, ErrInputTooLarge
	}
	return data, nil
}
