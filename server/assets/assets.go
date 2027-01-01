// Package assets has the files that are built into the server.
package assets

import _ "embed"

// InstallScript is the script of "GET /cli/install.sh".
//
//go:embed install.sh
var InstallScript []byte
