//go:build windows

package localmode

import (
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
)

// dialNamedPipe connects to an npipe:// endpoint and closes it again.
func dialNamedPipe(endpoint string, timeout time.Duration) error {
	path := strings.ReplaceAll(strings.TrimPrefix(endpoint, npipeScheme), "/", `\`)
	c, err := winio.DialPipe(path, &timeout)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the caller with the endpoint
	}
	return c.Close()
}
