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
	// ErrDuplicateAttachment indicates two attachments collide on the same target filename.
	ErrDuplicateAttachment = errors.New("duplicate attachment filename")
	// ErrPathEscape indicates a resolved destination escapes its target directory or traverses a symlink.
	ErrPathEscape = errors.New("destination path escapes target directory")
	// ErrFileExists indicates the destination file or symlink already exists and will not be overwritten.
	ErrFileExists = errors.New("destination file already exists")
	// ErrInputTooLarge indicates a local input file or stdin stream exceeded the allowed byte cap.
	ErrInputTooLarge = errors.New("input exceeds maximum allowed size")
)

var reservedDeviceNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// Attachment represents a decrypted attachment awaiting safe disk write.
type Attachment struct {
	RawName string
	Bytes   []byte
}

// PlannedWrite is a fully validated attachment write target.
type PlannedWrite struct {
	Name       string
	TargetPath string
	Bytes      []byte
}

func isUnsafeNameRune(r rune) bool {
	if r == '/' || r == '\\' || r == ':' || r == 0 {
		return true
	}
	if (r >= 0x00 && r <= 0x1f) || r == 0x7f {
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

// PrepareAttachmentWrites validates the target directory and all attachment destinations
// before any file is created on disk.
func PrepareAttachmentWrites(dir string, files []Attachment) ([]PlannedWrite, error) {
	if strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, 0) {
		return nil, fmt.Errorf("%w: invalid attachments directory", ErrPathEscape)
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot resolve attachments directory", ErrPathEscape)
	}
	linfo, err := os.Lstat(absDir)
	if err != nil {
		return nil, fmt.Errorf("attachments directory unavailable: %w", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: attachments directory must not be a symlink", ErrPathEscape)
	}
	if !linfo.IsDir() {
		return nil, fmt.Errorf("%w: attachments destination is not a directory", ErrPathEscape)
	}

	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot evaluate directory path", ErrPathEscape)
	}
	rinfo, err := os.Stat(realDir)
	if err != nil || !rinfo.IsDir() {
		return nil, fmt.Errorf("%w: resolved attachments path is not a directory", ErrPathEscape)
	}

	seen := make(map[string]struct{}, len(files))
	planned := make([]PlannedWrite, 0, len(files))

	for _, f := range files {
		safeName, err := ValidateAttachmentName(f.RawName)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(safeName)
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("%w: conflicting attachment names", ErrDuplicateAttachment)
		}
		seen[key] = struct{}{}

		absTarget, err := filepath.Abs(filepath.Join(absDir, safeName))
		if err != nil {
			return nil, fmt.Errorf("%w: cannot resolve attachment target", ErrPathEscape)
		}
		if err := verifyContainedSingleComponent(absDir, absTarget, safeName); err != nil {
			return nil, err
		}

		realTarget, err := filepath.Abs(filepath.Join(realDir, safeName))
		if err != nil {
			return nil, fmt.Errorf("%w: cannot resolve canonical attachment target", ErrPathEscape)
		}
		if err := verifyContainedSingleComponent(realDir, realTarget, safeName); err != nil {
			return nil, err
		}

		if _, statErr := os.Lstat(absTarget); statErr == nil {
			return nil, fmt.Errorf("%w: attachment target already exists", ErrFileExists)
		} else if !os.IsNotExist(statErr) {
			return nil, errors.New("cannot inspect attachment target")
		}

		planned = append(planned, PlannedWrite{
			Name:       safeName,
			TargetPath: absTarget,
			Bytes:      f.Bytes,
		})
	}

	return planned, nil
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

// WriteAttachments validates all attachments first and then writes them atomically with 0600 permissions.
// If any write fails mid-batch, any files created during the batch are removed.
func WriteAttachments(dir string, files []Attachment) ([]string, error) {
	planned, err := PrepareAttachmentWrites(dir, files)
	if err != nil {
		return nil, err
	}

	written := make([]string, 0, len(planned))
	for _, p := range planned {
		if err := writeNewPrivateFile(p.TargetPath, p.Bytes); err != nil {
			for _, created := range written {
				_ = os.Remove(created)
			}
			return nil, err
		}
		written = append(written, p.TargetPath)
	}
	return written, nil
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
