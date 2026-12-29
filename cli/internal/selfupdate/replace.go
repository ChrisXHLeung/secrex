package selfupdate

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Programs is an installation: the running program 'secrex', and 'secrex-verify' in the same folder.
type Programs struct {
	dir       string
	extension string
}

// oldProgram is a program that Windows did not let Replace delete, because it was running.
var oldProgram = regexp.MustCompile(`^secrex(-verify)?\.exe\.old-[0-9a-f]{16}$`)

func (p Programs) main() string   { return "secrex" + p.extension }
func (p Programs) verify() string { return "secrex-verify" + p.extension }

// Path returns the path of the program 'secrex'.
func (p Programs) Path() string { return filepath.Join(p.dir, p.main()) }

// Find returns the installation of the running program. Symbolic links to it are followed.
func Find() (Programs, error) {
	executable, err := os.Executable()
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err != nil {
		return Programs{}, fmt.Errorf("cannot find the file of the running program: %w", err)
	}
	p := Programs{dir: filepath.Dir(executable)}
	same := func(a, b string) bool { return a == b }
	if runtime.GOOS == "windows" {
		p.extension, same = ".exe", strings.EqualFold
	}
	if !same(filepath.Base(executable), p.main()) {
		return Programs{}, fmt.Errorf("the running program %s is not called %s", executable, p.main())
	}
	return p, p.check()
}

// check makes sure that nothing but regular files is replaced.
func (p Programs) check() error {
	for _, name := range []string{p.verify(), p.main()} {
		path := filepath.Join(p.dir, name)
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist) && name == p.verify():
			// Older versions did not have it.
		case err != nil:
			return err
		case !info.Mode().IsRegular():
			return fmt.Errorf("%s is not a regular file", path)
		}
	}
	return nil
}

// RemoveOld deletes what an earlier Replace on Windows had to leave behind. What is still running stays.
func (p Programs) RemoveOld() {
	if runtime.GOOS != "windows" {
		return
	}
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && oldProgram.MatchString(entry.Name()) {
			_ = os.Remove(filepath.Join(p.dir, entry.Name()))
		}
	}
}

// NewFolder creates a folder with a new name next to the programs, which only this user can open. A file can be moved from
// there to the programs in one step.
func (p Programs) NewFolder() (string, error) {
	return os.MkdirTemp(p.dir, ".secrex-update-")
}

// ReplaceError is an error of Replace.
type ReplaceError struct {
	// VerifyReplaced says that 'secrex-verify' is already the new version. 'secrex' is not.
	VerifyReplaced bool
	Err            error
}

func (e *ReplaceError) Error() string { return e.Err.Error() }
func (e *ReplaceError) Unwrap() error { return e.Err }

// Replace moves the two programs from the folder to the installation. 'secrex' is the last one, so that it can be updated
// again after any error. Each program is replaced completely or not at all. Every error is a *ReplaceError.
func (p Programs) Replace(folder string) error {
	if err := p.check(); err != nil {
		return &ReplaceError{Err: err}
	}
	if err := move(filepath.Join(folder, p.verify()), filepath.Join(p.dir, p.verify())); err != nil {
		return &ReplaceError{Err: err}
	}
	if err := move(filepath.Join(folder, p.main()), p.Path()); err != nil {
		return &ReplaceError{VerifyReplaced: true, Err: err}
	}
	if runtime.GOOS != "windows" {
		// Only a power failure right now could still undo the update, and it would leave complete programs.
		if dir, err := os.Open(p.dir); err == nil {
			_ = dir.Sync()
			_ = dir.Close()
		}
	}
	return nil
}

func move(from, to string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(from, to)
	}
	// Windows does not replace a running program, but lets it have another name.
	random := make([]byte, 8)
	rand.Read(random)
	old := to + ".old-" + hex.EncodeToString(random)
	err := os.Rename(to, old)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Rename(from, to)
	}
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		if undo := os.Rename(old, to); undo != nil {
			return fmt.Errorf("%w; the previous program is now %s", err, old)
		}
		return err
	}
	_ = os.Remove(old) // fails for a running program; see RemoveOld
	return nil
}
