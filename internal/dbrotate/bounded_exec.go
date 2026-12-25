package dbrotate

import (
	"bytes"
	"context"
	"io"
	"time"
)

// boundedExec gives every command its own deadline. It waits for the output itself, because closing the caller's
// context does not free a read that hangs. The command may go on inside the container after the deadline.
type boundedExec struct {
	inner Exec
	limit func(ctx context.Context) time.Duration
	// expired reports whether the last command ran out of time. Guarded by the lock of the database.
	expired bool
}

type execResult struct {
	out []byte
	err error
}

// ExecWithInput runs cmd and returns its whole output, or context.DeadlineExceeded once the limit has passed.
func (b *boundedExec) ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	// ref: 4f9e6cea943c
	b.expired = false
	var limit time.Duration
	if b.limit != nil {
		limit = b.limit(ctx)
	}
	if limit <= 0 {
		return b.inner.ExecWithInput(ctx, containerID, cmd, stdin)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan execResult, 1)
	go func() {
		rc, err := b.inner.ExecWithInput(ctx, containerID, cmd, stdin)
		if err != nil {
			done <- execResult{err: err}
			return
		}
		defer func() { _ = rc.Close() }()
		out, err := io.ReadAll(rc)
		done <- execResult{out: out, err: err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			b.expired = ctx.Err() != nil
			return nil, res.err
		}
		return io.NopCloser(bytes.NewReader(res.out)), nil
	case <-ctx.Done():
		b.expired = true
		return nil, ctx.Err()
	}
}
