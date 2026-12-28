package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/moby/moby/api/pkg/stdcopy"
	dockerclient "github.com/moby/moby/client"
)

// maxTailBytes bounds what one TailLogs call reads, so a runaway log line cannot bloat a failure record.
const maxTailBytes = 64 * 1024

var errTailFull = errors.New("log tail cap reached")

// TailLogs returns the last lines of a container's combined output through the Engine API, without timestamps.
func (c *Client) TailLogs(ctx context.Context, name string, lines int) (string, error) {
	tty, err := c.hasTTY(ctx, name)
	if err != nil {
		return "", fmt.Errorf("docker: tail logs %q: %w", name, err)
	}
	rc, err := c.openLogs(ctx, name, dockerclient.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(lines),
	})
	if err != nil {
		return "", fmt.Errorf("docker: tail logs %q: %w", name, err)
	}
	defer func() { _ = rc.Close() }()
	var buf bytes.Buffer
	w := &cappedWriter{w: &buf, left: maxTailBytes}
	if tty {
		_, err = io.Copy(w, rc)
	} else {
		_, err = stdcopy.StdCopy(w, w, rc)
	}
	if err != nil && !errors.Is(err, errTailFull) {
		return buf.String(), fmt.Errorf("docker: read logs %q: %w", name, err)
	}
	return buf.String(), nil
}

// hasTTY reports whether the container's log stream is raw: Docker only frames output without a terminal.
func (c *Client) hasTTY(ctx context.Context, name string) (bool, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, logReadLimits().Idle, ErrLogReadTimeout)
	defer cancel()
	resp, err := c.containerInspect(ctx, name)
	if err != nil {
		if errors.Is(context.Cause(ctx), ErrLogReadTimeout) {
			err = ErrLogReadTimeout
		}
		return false, err
	}
	return resp.Config != nil && resp.Config.Tty, nil
}

type cappedWriter struct {
	w    *bytes.Buffer
	left int
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	full := len(p) > c.left
	if full {
		p = p[:c.left]
	}
	c.left -= len(p)
	n, err := c.w.Write(p)
	if full {
		return n, errTailFull
	}
	return n, err
}
