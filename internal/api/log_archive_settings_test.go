package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestLogArchiveTuning(t *testing.T) {
	t.Setenv(envLogArchiveBackfillIntervals, "5")
	t.Setenv(envLogArchiveRetryAfter, "2h")
	rt, _ := newTestRouter(t)
	ctx := context.Background()

	if n, d := rt.LogArchiveTuning(ctx); n != 5 || d != 2*time.Hour {
		t.Fatalf("env seed = %d, %s, want 5, 2h", n, d)
	}
	for key, raw := range map[string]string{KeyLogArchiveBackfillIntervals: `7`, KeyLogArchiveRetryAfter: `"30m"`} {
		if _, err := rt.runtimeSettings.Set(ctx, key, json.RawMessage(raw), "test"); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	if n, d := rt.LogArchiveTuning(ctx); n != 7 || d != 30*time.Minute {
		t.Fatalf("saved value = %d, %s, want 7, 30m", n, d)
	}
	for key, raw := range map[string]string{KeyLogArchiveBackfillIntervals: `0`, KeyLogArchiveRetryAfter: `"1s"`} {
		if _, err := rt.runtimeSettings.Set(ctx, key, json.RawMessage(raw), "test"); err == nil {
			t.Fatalf("%s accepted %s, want it rejected", key, raw)
		}
	}
}
