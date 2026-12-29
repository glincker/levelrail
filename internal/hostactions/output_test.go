package hostactions

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestOutput(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	out, err := output(context.Background(), time.Minute, "sh", "-c", "echo kept; echo boom >&2; exit 1")
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(string(out), "kept") {
		t.Fatalf("out %q, err %v, want stdout kept and stderr in the error", out, err)
	}
	_, err = output(context.Background(), 10*time.Millisecond, "sleep", "5")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
}
