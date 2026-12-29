// Package selfupdate replaces the installed programs with those of a release that was verified before. It uses no network
// and starts no other program.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxProgramBytes is the largest file in an archive, and maxArchiveBytes the most that is read of an unpacked archive.
const (
	maxProgramBytes = 64 * 1024 * 1024
	maxArchiveBytes = 256 * 1024 * 1024
)

// ErrArchive indicates an archive that does not have the expected content.
var ErrArchive = errors.New("unexpected content of the archive")

func badArchive(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrArchive, fmt.Sprintf(format, args...))
}

// Unpack writes the two programs in the archive as new executable files to dir. Of the other files, it only checks the
// names and types. Whatever cannot be a regular release is an error with ErrArchive.
func (p Programs) Unpack(archive, dir string) error {
	u := unpacker{dir: dir, missing: map[string]bool{p.main(): true, p.verify(): true}, seen: map[string]bool{}}
	read := u.tarGz
	if strings.HasSuffix(archive, ".zip") {
		read = u.zip
	}
	if err := read(archive); err != nil {
		return err
	}
	for name := range u.missing {
		return badArchive("%s is missing", name)
	}
	return nil
}

type unpacker struct {
	dir     string
	missing map[string]bool
	seen    map[string]bool
}

func (u *unpacker) tarGz(archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return badArchive("it is not a gzip file")
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: maxArchiveBytes}
	for r := tar.NewReader(limited); ; {
		header, err := r.Next()
		if err == io.EOF && limited.N > 0 {
			return nil
		}
		if err != nil {
			return badArchive("it is damaged or too large")
		}
		directory := header.Typeflag == tar.TypeDir
		if !directory && header.Typeflag != tar.TypeReg {
			return badArchive("%q is not a regular file", header.Name)
		}
		if err := u.entry(header.Name, directory, header.Size, func() (io.ReadCloser, error) { return io.NopCloser(r), nil }); err != nil {
			return err
		}
	}
}

func (u *unpacker) zip(archive string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return badArchive("it is not a ZIP file")
	}
	defer r.Close()
	for _, f := range r.File {
		directory := f.Mode().IsDir()
		if !directory && !f.Mode().IsRegular() {
			return badArchive("%q is not a regular file", f.Name)
		}
		if f.UncompressedSize64 > maxProgramBytes {
			return badArchive("%q is too large", f.Name)
		}
		if err := u.entry(f.Name, directory, int64(f.UncompressedSize64), f.Open); err != nil {
			return err
		}
	}
	return nil
}

func (u *unpacker) entry(name string, directory bool, size int64, open func() (io.ReadCloser, error)) error {
	plain := strings.TrimSuffix(name, "/")
	if plain == "" || strings.ContainsAny(plain, "\\:\x00") || path.IsAbs(plain) || plain != path.Clean(plain) ||
		plain == ".." || strings.HasPrefix(plain, "../") {
		return badArchive("the name %q is not allowed", name)
	}
	if key := strings.ToLower(plain); u.seen[key] {
		return badArchive("the name %q is there twice", name)
	} else {
		u.seen[key] = true
	}
	switch {
	case size > maxProgramBytes:
		return badArchive("%q is too large", name)
	case !u.missing[name]:
		return nil
	case directory || size == 0:
		return badArchive("%q is not a program", name)
	}
	r, err := open()
	if err != nil {
		return badArchive("%q cannot be read", name)
	}
	defer r.Close()
	if err := writeProgram(filepath.Join(u.dir, name), r, size); err != nil {
		if errors.Is(err, errSource) {
			return badArchive("%q is damaged", name)
		}
		return err
	}
	delete(u.missing, name)
	return nil
}

// errSource indicates that the content of a program could not be read completely from the archive.
var errSource = errors.New("the program is damaged")

// source marks the errors of a reader, to tell them from those of the file that is written.
type source struct{ io.Reader }

func (s source) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	if err != nil && err != io.EOF {
		err = errSource
	}
	return n, err
}

func writeProgram(path string, r io.Reader, size int64) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	// One byte more than expected shows a wrong size, and the ZIP reader checks its checksum only at the end.
	written, err := io.Copy(f, io.LimitReader(source{r}, size+1))
	if err != nil {
		return err
	}
	if written != size {
		return errSource
	}
	// Independent of the umask.
	if err := f.Chmod(0o755); err != nil {
		return err
	}
	return f.Sync()
}
