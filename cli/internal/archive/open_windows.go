package archive

import "os"

// openForReading opens path. Windows named pipes are not part of the file system, so this cannot wait for
// one. The caller detects a symlink by comparing the opened file with the one it inspected.
func openForReading(path string) (*os.File, error) {
	return os.Open(path)
}
