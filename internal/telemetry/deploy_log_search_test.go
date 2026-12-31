package telemetry_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestSearchDeployLogAttempts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now()
	if err := db.WriteDeployLogBatch(ctx, []telemetry.DeployLogEntry{
		{AttemptID: "a", Stream: "stdout", Timestamp: now, Message: "npm ERR! missing script"},
		{AttemptID: "b", Stream: "stdout", Timestamp: now, Message: "100 percent done"},
		{AttemptID: "other", Stream: "stdout", Timestamp: now, Message: "npm err! elsewhere"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := db.SearchDeployLogAttempts(ctx, []string{"a", "b"}, "npm err!")
	if err != nil || len(got) != 1 || !got["a"] {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err = db.SearchDeployLogAttempts(ctx, []string{"a", "b"}, "100%"); err != nil || len(got) != 0 {
		t.Fatalf("wildcard not escaped: %v, %v", got, err)
	}
}
