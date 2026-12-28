package docker

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitExecExit(t *testing.T) {
	calls := 0
	code, err := waitExecExit(context.Background(), time.Millisecond, func(context.Context) (bool, int, error) {
		calls++
		if calls < 3 {
			return true, 0, nil
		}
		return false, 7, nil
	})
	if err != nil || code != 7 || calls != 3 {
		t.Fatalf("code = %d, err = %v, calls = %d, want the code reported once it stopped", code, err, calls)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err = waitExecExit(ctx, time.Millisecond, func(context.Context) (bool, int, error) { return true, 0, nil })
	var exit *ExecExitError
	if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &exit) {
		t.Fatalf("still running: err = %v, want the context error", err)
	}
}
