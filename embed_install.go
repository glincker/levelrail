// Package levelrail only carries the installer script so the CLI can ship its
// own verified copy next to the binary.
package levelrail

import _ "embed"

// InstallScript is the install.sh of the release this binary was built from.
//
//go:embed install.sh
var InstallScript []byte
