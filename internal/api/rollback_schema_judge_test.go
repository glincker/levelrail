package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestSchemaJudgeIsRegisteredForAlerting(t *testing.T) {
	t.Parallel()
	if alerting.JudgeSchemaChanges == nil {
		t.Fatal("no schema judge registered, auto-rollback would never warn")
	}
	now := time.Now().UTC()
	changes, err := json.Marshal([]map[string]string{{"object": "column", "kind": "removed", "schema": "public", "table": "orders", "name": "total"}})
	if err != nil {
		t.Fatal(err)
	}
	rows := []store.DatabaseSchemaChange{{At: now.Format(time.RFC3339), Changes: string(changes), Deploys: "[]"}}
	got, err := alerting.JudgeSchemaChanges(rows, "web", now.Add(-time.Hour), time.Time{})
	if err != nil || got != 1 {
		t.Fatalf("breaking = %d, %v, want 1", got, err)
	}
}
