//go:build !windows

package localmode

import (
	"errors"
	"time"
)

// dialNamedPipe is only reachable on Windows, where an engine listens on a named pipe.
func dialNamedPipe(string, time.Duration) error {
	return errors.New("named pipes exist only on Windows")
}
