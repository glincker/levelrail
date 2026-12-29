package docker

import (
	"context"
	"time"
)

// execExitPoll spaces the inspects of an exec whose output closed before the command ended.
const execExitPoll = 200 * time.Millisecond

// waitExecExit returns the exit code once inspect reports the command stopped. Output can end first,
// and a running command has no exit code, which must not read as success.
func waitExecExit(ctx context.Context, every time.Duration, inspect func(context.Context) (running bool, code int, err error)) (int, error) {
	// ref: 11e8613a7b7c
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		running, code, err := inspect(ctx)
		if err != nil {
			return 0, err
		}
		if !running {
			return code, nil
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-ticker.C:
		}
	}
}
