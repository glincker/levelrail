package dbmask

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// InputExecer is the container runtime surface masking needs.
type InputExecer interface {
	ExecWithInput(ctx context.Context, containerName string, cmd []string, input io.Reader) (io.ReadCloser, error)
}

const maxOutputBytes = 64 << 20

// Masking a large table can outlast a statement_timeout set on the server.
var psqlCmd = []string{"sh", "-c", `PGOPTIONS="-c statement_timeout=0" exec psql -X -q -tA --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

// Container runs scripts with psql inside a Postgres container, fed on stdin so no text reaches a shell.
type Container struct{ Runtime InputExecer }

// SQL implements Executor.
func (c Container) SQL(ctx context.Context, containerName, script string) (string, error) {
	// ref: 6bd257ee39f6
	rc, err := c.Runtime.ExecWithInput(ctx, containerName, psqlCmd, strings.NewReader(script))
	if err != nil {
		return "", fmt.Errorf("dbmask: exec in %q: %w", containerName, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, maxOutputBytes))
	if err != nil {
		return "", fmt.Errorf("dbmask: script in %q: %w", containerName, err)
	}
	return string(out), nil
}
