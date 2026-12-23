// Package archive packs the one file or folder attached to a secret into a tar.gz and unpacks it again.
//
// The sender and the recipient use the same limits, the same path rules, and the same way of counting, so
// that everything that can be sent can also be received.
package archive

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
)

const (
	// MaxArchiveBytes limits the compressed tar.gz.
	MaxArchiveBytes = crypto.MaxAttachmentBytes
	// MaxContentBytes limits the sum of the sizes of all regular files.
	MaxContentBytes = 52428800
	// MaxEntries limits the number of files and folders, including the attached folder itself.
	MaxEntries = 1000

	// maxPathBytes limits a path within the archive. It is the longest path that macOS accepts.
	maxPathBytes = 1024
	// maxStreamBytes limits everything that gzip may produce: the content, and for every entry its header,
	// extended header, and padding. A PAX header for the longest path needs less than half of this.
	maxStreamBytes = MaxContentBytes + (MaxEntries+4)*8192

	blockBytes = 512
	fileMode   = 0o600
	folderMode = 0o700
)

var (
	// ErrLimit indicates that a file or folder is too large to be sent.
	ErrLimit = errors.New("attachment limit exceeded")
	// ErrName indicates a name that recipients would refuse.
	ErrName = errors.New("name not allowed")
	// ErrKind indicates that the path to attach is neither a regular file nor a folder.
	ErrKind = errors.New("not a regular file or folder")
	// ErrChanged indicates that a file or folder was replaced or modified while it was in use.
	ErrChanged = errors.New("changed while it was being used")
	// ErrInvalid indicates an archive that is damaged or breaks the rules. Unpacking it again cannot succeed.
	ErrInvalid = errors.New("invalid attachment archive")
)

// validatePath checks a slash-separated path within an archive, without the slash at the end of a folder.
func validatePath(path string) error {
	if len(path) > maxPathBytes {
		return fmt.Errorf("the path is longer than %d bytes", maxPathBytes)
	}
	for _, segment := range strings.Split(path, "/") {
		if err := filesafe.CheckPathSegment(segment); err != nil {
			return err
		}
	}
	return nil
}

// pathSet records the entries of an archive and refuses those that could not be unpacked next to them.
type pathSet struct {
	root    string
	entries map[string]entry
}

// add checks an entry. Every folder must come before its contents, and everything belongs to a single file
// or folder at the top. Names that differ only in case are the same file on Windows and macOS.
func (s *pathSet) add(e entry) error {
	if err := validatePath(e.path); err != nil {
		return err
	}
	key := foldCase(e.path)
	if other, taken := s.entries[key]; taken {
		if other.path == e.path {
			return errors.New("the path appears twice")
		}
		return fmt.Errorf("it differs only in upper and lower case from %q, and Windows and macOS cannot store both", other.path)
	}
	if slash := strings.LastIndexByte(e.path, '/'); slash >= 0 {
		parent, ok := s.entries[foldCase(e.path[:slash])]
		if !ok || !parent.folder || parent.path != e.path[:slash] {
			return errors.New("its folder is missing")
		}
	} else if s.root != "" {
		return errors.New("it is not in the attached folder")
	} else {
		s.root = e.path
	}
	if s.entries == nil {
		s.entries = make(map[string]entry)
	}
	s.entries[key] = e
	return nil
}

// foldCase maps strings that differ only in case to the same string.
func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			smallest = min(smallest, next)
		}
		return smallest
	}, s)
}

// entry is one file or folder in an archive.
type entry struct {
	path   string
	folder bool
	size   int64
}

// node is a file or folder on disk whose identity was recorded.
type node struct {
	path string
	info os.FileInfo
}

// inspect records what path is, without following a symlink.
func inspect(path string) (node, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return node{}, err
	}
	// Windows looks up the identity only when it is first compared. Do that now, not after a swap.
	os.SameFile(info, info)
	return node{path: path, info: info}, nil
}

func (n node) isFile() bool   { return n.info.Mode().IsRegular() }
func (n node) isFolder() bool { return n.info.Mode().Type() == os.ModeDir }

// unchanged reports whether every path still leads to what was recorded.
func unchanged(nodes ...node) bool {
	for _, n := range nodes {
		now, err := inspect(n.path)
		if err != nil || now.info.Mode().Type() != n.info.Mode().Type() || !os.SameFile(now.info, n.info) {
			return false
		}
	}
	return true
}

// reason removes the local path from a file system error. The caller names the path, safely quoted.
func reason(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
