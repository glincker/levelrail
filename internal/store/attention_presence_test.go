package store

import (
	"context"
	"testing"
)

func TestAttentionTablesWithRows(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	found, err := db.AttentionTablesWithRows(ctx)
	if err != nil {
		t.Fatalf("probe empty: %v", err)
	}
	if found["silences"] || len(found) != len(attentionTables) {
		t.Fatalf("empty database: %v", found)
	}
	if err := db.CreateSilence(ctx, Silence{ID: "s1", IssueKey: "k", Scope: "issue"}); err != nil {
		t.Fatalf("create silence: %v", err)
	}
	found, err = db.AttentionTablesWithRows(ctx)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !found["silences"] || found["stacks"] {
		t.Fatalf("after one silence: %v", found)
	}
}
