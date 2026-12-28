package api

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRunHostCommand(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	out, err := runHostCommand(context.Background(), time.Minute, "sh", "-c", "echo kept; echo boom >&2; exit 1")
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(string(out), "kept") {
		t.Fatalf("out %q, err %v, want stdout kept and stderr in the error", out, err)
	}
	_, err = runHostCommand(context.Background(), 10*time.Millisecond, "sleep", "5")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
}
