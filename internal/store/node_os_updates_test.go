package store

import (
	"context"
	"testing"
)

func TestNodeOSUpdatesGateDefaultsOffAndRevokes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveNode(ctx, testNode("n1", "worker")); err != nil {
		t.Fatalf("save node: %v", err)
	}
	check := func(want bool) {
		t.Helper()
		got, err := db.NodeOSUpdatesEnabled(ctx, "n1")
		if err != nil || got != want {
			t.Fatalf("enabled = %v, %v, want %v", got, err, want)
		}
	}
	check(false)
	for range 2 {
		if err := db.SetNodeOSUpdates(ctx, "n1", true, "root"); err != nil {
			t.Fatalf("enable: %v", err)
		}
	}
	check(true)
	if err := db.SetNodeOSUpdates(ctx, "n1", false, "root"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	check(false)
}
