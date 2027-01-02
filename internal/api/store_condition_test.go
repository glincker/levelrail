package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
)

type recordingConditionWriter struct {
	controller string
	conditions []reconcile.Condition
}

func (w *recordingConditionWriter) UpsertConditions(_ context.Context, controller string, conditions []reconcile.Condition) error {
	w.controller, w.conditions = controller, conditions
	return nil
}

func TestStoreConditionRedactsMessage(t *testing.T) {
	w := &recordingConditionWriter{}
	if err := storeCondition(context.Background(), w, "database/main", reconcile.Condition{Reason: "Restarting", Message: "dial https://abc123token@db.example.com refused"}); err != nil {
		t.Fatal(err)
	}
	if w.controller != "database/main" || len(w.conditions) != 1 || w.conditions[0].Message != "dial https://[redacted]@db.example.com refused" {
		t.Errorf("stored %q %+v, want one redacted condition", w.controller, w.conditions)
	}
}

// A handler that writes conditions directly would skip the redaction.
func TestConditionsAreWrittenThroughStoreCondition(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // this package's own source files
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(src), ".UpsertConditions(ctx")
		calls += n
		if n > 0 && f != "database_stop_start.go" {
			t.Errorf("%s calls UpsertConditions directly, use storeCondition", f)
		}
	}
	if calls != 1 {
		t.Errorf("found %d direct calls, want only the one in storeCondition", calls)
	}
}
