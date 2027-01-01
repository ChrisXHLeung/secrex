// Package licenses has the licenses of everything that is linked into the server. The Dockerfile compares them with the sources.
package licenses

import (
	"embed"
	"fmt"
	"io"
)

//go:embed *.txt
var files embed.FS

// Write writes all licenses.
func Write(to io.Writer) error {
	entries, err := files.ReadDir(".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		text, err := files.ReadFile(entry.Name())
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(to, "===== %s =====\n\n%s\n", entry.Name(), text); err != nil {
			return err
		}
	}
	return nil
}
