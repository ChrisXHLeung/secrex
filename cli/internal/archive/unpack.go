package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
)

// Archive is a tar.gz that was checked completely.
type Archive struct {
	// Name is the name of the file or folder at the top.
	Name string
	// Folder reports whether that is a folder.
	Folder bool
	// Files is the number of regular files.
	Files int

	data []byte
}

// Open checks a whole archive without writing anything. All its errors are ErrInvalid.
func Open(data []byte) (*Archive, error) {
	a := &Archive{data: data}
	err := read(data, func(e entry, content io.Reader) error {
		if a.Name == "" {
			a.Name, a.Folder = e.path, e.folder
		}
		if !e.folder {
			a.Files++
		}
		_, err := io.Copy(io.Discard, content)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return a, nil
}

// countingReader counts what was read and fails once it is more than limit.
type countingReader struct {
	r     io.Reader
	count int64
	limit int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.count += int64(n)
	if c.count > c.limit {
		return 0, errors.New("it unpacks to more data than allowed")
	}
	return n, err
}

// read passes every entry to use, in order, and applies all rules for archives. Whatever use leaves unread
// is an error, because it means that the content was not used completely.
func read(data []byte, use func(e entry, content io.Reader) error) error {
	if len(data) == 0 || len(data) > MaxArchiveBytes {
		return errors.New("its size is not allowed")
	}
	compressed := bytes.NewReader(data)
	decompressor, err := gzip.NewReader(compressed)
	if err != nil {
		return errors.New("it is not gzip data")
	}
	decompressor.Multistream(false)
	stream := &countingReader{r: decompressor, limit: maxStreamBytes}
	reader := tar.NewReader(stream)

	var seen pathSet
	var content int64
	for {
		// Where the next header or the end marker must start.
		next := (stream.count + blockBytes - 1) / blockBytes * blockBytes
		header, err := reader.Next()
		if err == io.EOF {
			// The tar package also accepts archives without the two empty blocks at the end.
			if stream.count != next+2*blockBytes {
				return errors.New("it is incomplete")
			}
			break
		}
		if err != nil {
			return fmt.Errorf("it is damaged or incomplete: %w", err)
		}
		e, err := checkHeader(header)
		if err == nil {
			err = seen.add(e)
		}
		if err != nil {
			return fmt.Errorf("%q is not allowed: %w", e.path, err)
		}
		if len(seen.entries) > MaxEntries {
			return fmt.Errorf("it has more than %d files and folders", MaxEntries)
		}
		if e.size > MaxContentBytes-content {
			return fmt.Errorf("its files have more than %d bytes in total", MaxContentBytes)
		}
		content += e.size
		if err := use(e, reader); err != nil {
			return err
		}
		if n, err := io.Copy(io.Discard, reader); err != nil {
			return fmt.Errorf("it is damaged or incomplete: %w", err)
		} else if n != 0 {
			return fmt.Errorf("%q was not read completely", e.path)
		}
	}
	if seen.root == "" {
		return errors.New("it is empty")
	}
	// Empty blocks after the end marker are normal padding. Reading to the end also verifies the checksum.
	if err := onlyZeros(stream); err != nil {
		return err
	}
	if stream.count%blockBytes != 0 {
		return errors.New("it has extra data at the end")
	}
	if compressed.Len() != 0 {
		return errors.New("it has extra data after the gzip data")
	}
	return nil
}

func checkHeader(header *tar.Header) (entry, error) {
	e := entry{path: header.Name, size: header.Size}
	switch header.Typeflag {
	case tar.TypeReg:
	case tar.TypeDir:
		e.folder = true
		e.path = strings.TrimSuffix(e.path, "/")
		if e.size != 0 {
			return e, errors.New("a folder cannot have content")
		}
	default:
		return e, errors.New("only regular files and folders are accepted")
	}
	if e.size < 0 {
		return e, errors.New("its size is not valid")
	}
	for key := range header.PAXRecords {
		if strings.HasPrefix(key, "GNU.sparse.") {
			return e, errors.New("sparse files are not accepted")
		}
	}
	return e, nil
}

func onlyZeros(r io.Reader) error {
	buffer := make([]byte, 4096)
	for {
		n, err := r.Read(buffer)
		for _, b := range buffer[:n] {
			if b != 0 {
				return errors.New("it has extra data at the end")
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("it is damaged or incomplete: %w", err)
		}
	}
}

// Extract unpacks the archive into dir, an existing folder, and returns the path of the new file or folder.
// Nothing that exists is overwritten. After a failure, or when ctx is canceled, everything created by this
// call is removed again, and nothing else. With again, content that an earlier attempt already unpacked
// completely counts as unpacked.
func (a *Archive) Extract(ctx context.Context, dir string, again bool) (string, error) {
	absDir, err := filesafe.CheckOutputDir(dir)
	if err != nil {
		return "", err
	}
	base, err := inspect(absDir)
	if err != nil {
		return "", fmt.Errorf("directory unavailable: %w", reason(err))
	}
	target := filepath.Join(absDir, a.Name)
	if _, err := os.Lstat(target); err == nil {
		if again && a.matches(base) {
			return target, nil
		}
		return "", fmt.Errorf("%w: %q is already in that folder and was not changed; move it away or choose another folder", filesafe.ErrFileExists, a.Name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("cannot create %q: %w", a.Name, reason(err))
	}

	x := &extractor{ctx: ctx, base: base, folders: make(map[string]node)}
	if err := read(a.data, x.create); err != nil {
		if left := x.undo(); left != "" {
			err = fmt.Errorf("%w; the incomplete %q could not be removed, so delete it before you try again", err, left)
		}
		return "", err
	}
	return target, nil
}

type extractor struct {
	ctx     context.Context
	base    node
	folders map[string]node // by path in the archive
	created []node
}

// local returns the path on disk and the folders that lead to it. They are the output folder and folders
// created by this call.
func (x *extractor) local(path string) (string, []node) {
	chain := []node{x.base}
	for i := range path {
		if path[i] == '/' {
			chain = append(chain, x.folders[path[:i]])
		}
	}
	return filepath.Join(x.base.path, filepath.FromSlash(path)), chain
}

func (x *extractor) create(e entry, content io.Reader) error {
	if x.ctx.Err() != nil {
		return errors.New("unpacking was interrupted")
	}
	path, parents := x.local(e.path)
	if !unchanged(parents...) {
		return fmt.Errorf("cannot create %q: a folder %w", e.path, ErrChanged)
	}
	var err error
	if e.folder {
		err = x.createFolder(e.path, path)
	} else {
		err = x.createFile(path, parents, e.size, content)
	}
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %q was not overwritten", filesafe.ErrFileExists, e.path)
	}
	if err != nil {
		return fmt.Errorf("cannot create %q: %w", e.path, reason(err))
	}
	return nil
}

func (x *extractor) createFolder(name, path string) error {
	if err := os.Mkdir(path, folderMode); err != nil {
		return err
	}
	folder, err := inspect(path)
	if err != nil {
		_ = os.Remove(path)
		return err
	}
	if !folder.isFolder() {
		return ErrChanged
	}
	x.created = append(x.created, folder)
	x.folders[name] = folder
	return nil
}

func (x *extractor) createFile(path string, parents []node, size int64, content io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	file := node{path: path, info: info}
	x.created = append(x.created, file)
	if !unchanged(append(parents, file)...) {
		err = ErrChanged
	}
	if err == nil {
		var n int64
		if n, err = io.Copy(f, content); err == nil && n != size {
			err = io.ErrUnexpectedEOF
		}
	}
	if err == nil {
		// The server may delete its copy right after this.
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// undo removes what this call created, contents first, and returns the name of the top item if it is still
// there. A folder that got other content in the meantime stays.
func (x *extractor) undo() string {
	for i := len(x.created) - 1; i >= 0; i-- {
		if n := x.created[i]; unchanged(n) {
			_ = os.Remove(n.path)
		}
	}
	if len(x.created) > 0 && unchanged(x.created[0]) {
		return filepath.Base(x.created[0].path)
	}
	return ""
}

var errDifferent = errors.New("different content")

// matches reports whether the folder already has everything in the archive with the same content.
func (a *Archive) matches(base node) bool {
	return read(a.data, func(e entry, content io.Reader) error {
		item, err := inspect(filepath.Join(base.path, filepath.FromSlash(e.path)))
		if err != nil {
			return err
		}
		if e.folder {
			// Folders come before their contents, so no path leads through a symlink.
			if !item.isFolder() {
				return errDifferent
			}
			return nil
		}
		if !item.isFile() || item.info.Size() != e.size {
			return errDifferent
		}
		f, _, err := open(e.path, []node{item})
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		expected, actual := make([]byte, 32*1024), make([]byte, 32*1024)
		for {
			n, err := io.ReadFull(content, expected)
			if n > 0 {
				if _, readErr := io.ReadFull(f, actual[:n]); readErr != nil || !bytes.Equal(expected[:n], actual[:n]) {
					return errDifferent
				}
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}) == nil
}
