package telemetry

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
)

func TestStreamErrorLevel(t *testing.T) {
	for err, want := range map[error]slog.Level{
		fmt.Errorf("docker: logs a: %w", cerrdefs.ErrNotFound):    slog.LevelDebug,
		errors.New("agent: Error response: No such container: a"): slog.LevelDebug,
		errors.New("docker: logs a: connection refused"):          slog.LevelError,
	} {
		if got := streamErrorLevel(err); got != want {
			t.Errorf("%v = %v, want %v", err, got, want)
		}
	}
}
