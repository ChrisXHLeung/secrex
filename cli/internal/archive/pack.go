package archive

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Packed is a file or folder that is ready to be encrypted.
type Packed struct {
	Data []byte
	// Skipped is the number of symlinks and special files in the folder that were left out.
	Skipped int
}

var errCompressedLimit = fmt.Errorf("%w: the attachment is larger than 5 MiB (%d bytes) after compression", ErrLimit, MaxArchiveBytes)

// limitedBuffer fails as soon as more than MaxArchiveBytes are written. It never grows, so that no copy of
// the content is left behind in memory.
type limitedBuffer struct {
	data []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > cap(b.data)-len(b.data) {
		return 0, errCompressedLimit
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

type packer struct {
	tar     *tar.Writer
	seen    pathSet
	content int64
	skipped int
}

// Pack puts the file or folder at path into a tar.gz. It holds names, contents, and empty folders, but no
// owners, permissions, times, or local paths. Symlinks are never followed.
func Pack(path string) (Packed, error) {
	root, err := resolve(path)
	if err != nil {
		return Packed{}, err
	}
	buffer := &limitedBuffer{data: make([]byte, 0, MaxArchiveBytes)}
	packed := false
	defer func() {
		if !packed {
			clear(buffer.data)
		}
	}()
	compressor := gzip.NewWriter(buffer)
	p := &packer{tar: tar.NewWriter(compressor)}

	name := filepath.Base(root.path)
	switch {
	case root.isFile():
		err = p.addFile(name, root)
	case root.isFolder():
		err = p.addFolder(name, []node{root})
	case root.info.Mode()&os.ModeSymlink != 0:
		err = fmt.Errorf("%w: %q is a symbolic link; attach the file or folder it leads to", ErrKind, path)
	default:
		err = fmt.Errorf("%w: %q", ErrKind, path)
	}
	if err == nil {
		err = p.tar.Close()
	}
	if err == nil {
		err = compressor.Close()
	}
	if err != nil {
		return Packed{}, err
	}
	// Never send what the recipient could not unpack.
	if _, err := Open(buffer.data); err != nil {
		return Packed{}, fmt.Errorf("the packed attachment failed its check: %w", err)
	}
	packed = true
	return Packed{Data: buffer.data, Skipped: p.skipped}, nil
}

// resolve finds the absolute path, so that "." and ".." get a real name.
func resolve(path string) (node, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return node{}, fmt.Errorf("%w: the path is empty or invalid", ErrKind)
	}
	target, err := os.Stat(path)
	if err != nil {
		// A symlink that leads nowhere is still reported as a symlink.
		if link, linkErr := os.Lstat(path); linkErr != nil || link.Mode()&os.ModeSymlink == 0 {
			return node{}, fmt.Errorf("cannot open %q: %w", path, reason(err))
		}
	}
	absPath := path
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err == nil && filepath.VolumeName(path) == "" && !os.IsPathSeparator(path[0]) {
			// The current folder may have been entered through a symlink.
			if realCwd, linkErr := filepath.EvalSymlinks(cwd); linkErr == nil {
				cwd = realCwd
			}
			absPath = filepath.Join(cwd, path)
		}
		if err != nil {
			return node{}, fmt.Errorf("cannot find the current folder: %w", reason(err))
		}
	}
	if absPath, err = filepath.Abs(absPath); err != nil {
		return node{}, fmt.Errorf("cannot resolve %q: %w", path, reason(err))
	}
	if filepath.Dir(absPath) == absPath || absPath == filepath.VolumeName(absPath) {
		return node{}, fmt.Errorf("%w: %q is the top of a drive or file system; attach a folder in it", ErrKind, path)
	}
	root, err := inspect(absPath)
	if err != nil {
		return node{}, fmt.Errorf("cannot open %q: %w", path, reason(err))
	}
	// ".." after a symlink leads somewhere else for the system than in the text of the path.
	if target != nil && root.info.Mode()&os.ModeSymlink == 0 && !os.SameFile(target, root.info) {
		return node{}, fmt.Errorf("%w: %q goes through a symbolic link; give the path without it", ErrKind, path)
	}
	return root, nil
}

// add writes the header of an entry after checking the names and limits.
func (p *packer) add(e entry) error {
	if err := p.seen.add(e); err != nil {
		return fmt.Errorf("%w: %q cannot be sent: %v", ErrName, e.path, err)
	}
	if len(p.seen.entries) > MaxEntries {
		return fmt.Errorf("%w: the folder has more than %d files and folders, including itself", ErrLimit, MaxEntries)
	}
	if e.size > MaxContentBytes-p.content {
		return fmt.Errorf("%w: the files are larger than 50 MiB (%d bytes) in total before compression", ErrLimit, MaxContentBytes)
	}
	p.content += e.size
	header := &tar.Header{Typeflag: tar.TypeReg, Name: e.path, Size: e.size, Mode: fileMode}
	if e.folder {
		header.Typeflag, header.Name, header.Mode = tar.TypeDir, e.path+"/", folderMode
	}
	return p.tar.WriteHeader(header)
}

// open opens the last of the nodes, which lead from the attached folder to it, and makes sure that none of
// them was replaced since it was inspected.
func open(name string, chain []node) (*os.File, os.FileInfo, error) {
	target := chain[len(chain)-1]
	f, err := openForReading(target.path)
	if err != nil {
		if !unchanged(chain...) {
			err = ErrChanged
		}
		return nil, nil, fmt.Errorf("cannot read %q: %w", name, reason(err))
	}
	info, err := f.Stat()
	if err == nil && (info.Mode().Type() != target.info.Mode().Type() || !os.SameFile(info, target.info) || !unchanged(chain...)) {
		err = ErrChanged
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("cannot read %q: %w", name, reason(err))
	}
	return f, info, nil
}

func (p *packer) addFile(name string, chain ...node) error {
	f, info, err := open(name, chain)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := p.add(entry{path: name, size: info.Size()}); err != nil {
		return err
	}
	// Reading one more byte than expected reveals a file that is still growing.
	n, err := io.Copy(p.tar, io.LimitReader(f, info.Size()))
	if err == nil && n == info.Size() {
		n, err = io.CopyN(io.Discard, f, 1)
		if n == 0 && errors.Is(err, io.EOF) {
			return nil
		}
	}
	switch {
	case errors.Is(err, ErrLimit):
		return err
	case err != nil && !errors.Is(err, io.EOF):
		return fmt.Errorf("cannot read %q: %w", name, reason(err))
	}
	return fmt.Errorf("cannot read %q: %w", name, ErrChanged)
}

func (p *packer) addFolder(name string, chain []node) error {
	if err := p.add(entry{path: name, folder: true}); err != nil {
		return err
	}
	f, _, err := open(name, chain)
	if err != nil {
		return err
	}
	children, err := f.Readdirnames(-1)
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("cannot read %q: %w", name, reason(err))
	}
	sort.Strings(children)
	folder := chain[len(chain)-1]
	for _, child := range children {
		childName := name + "/" + child
		item, err := inspect(filepath.Join(folder.path, child))
		if err != nil {
			return fmt.Errorf("cannot read %q: %w", childName, reason(err))
		}
		// A full slice expression, so that siblings never share the added element.
		childChain := append(chain[:len(chain):len(chain)], item)
		switch {
		case item.isFile():
			err = p.addFile(childName, childChain...)
		case item.isFolder():
			err = p.addFolder(childName, childChain)
		default:
			p.skipped++
		}
		if err != nil {
			return err
		}
	}
	return nil
}
