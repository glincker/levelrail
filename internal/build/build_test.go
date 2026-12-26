package build

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestSlogProgress(_ *testing.T) {
	// A lightweight smoke test: SlogProgress is a formatting adapter, not
	// business logic, so this just proves it doesn't panic on any of the
	// event shapes Build actually produces, including a nil logger.
	fn := SlogProgress(nil)
	fn(ProgressEvent{Step: "build", Error: "boom", Completed: true})
	fn(ProgressEvent{Step: "build", Cached: true, Completed: true})
	fn(ProgressEvent{Log: "some output"})
	fn(ProgressEvent{}) // no-op shape: none of Error/Completed/Log set
}

func TestSlogProgressMasksRegisteredSecret(t *testing.T) {
	const canary = "slog-canary-secret-4410" //nolint:gosec // synthetic test value
	secretmask.Add(canary)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	fn := SlogProgress(log)
	fn(ProgressEvent{Step: "build", Log: "TOKEN=" + canary})
	fn(ProgressEvent{Step: "build", Error: "failed with " + canary})
	if strings.Contains(buf.String(), canary) {
		t.Errorf("slog output carries the secret: %q", buf.String())
	}
}
