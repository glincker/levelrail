package store

import (
	"context"
	"path/filepath"
	"testing"
)

// An upgraded row that already had a container must not keep a pending discard.
func TestMigration4052_UpgradedDatabaseIsNeverDiscarded(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(4051))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, step, status, choice, wantChoice string
		wantResolved                           bool
	}{
		{name: "created", step: "create_container", status: "done", wantResolved: true},
		{name: "started", step: "start", status: "done", wantResolved: true},
		{name: "ready", step: "ready", status: "done", wantResolved: true},
		{name: "failed", step: "create_container", status: "failed", wantChoice: "discard"},
		{name: "early", step: "pull_image", status: "done", wantChoice: "discard"},
		{name: "reused", step: "ready", status: "done", choice: "reuse", wantChoice: "reuse", wantResolved: true},
	}
	for _, tc := range cases {
		choice := tc.choice
		if choice == "" {
			choice = "discard"
		}
		if err := old.CreateDesiredDatabase(ctx, DesiredDatabase{Name: tc.name, Engine: EngineRedis, Version: "7", ExistingVolume: choice}); err != nil {
			t.Fatal(err)
		}
		if err := old.AppendDatabaseProvisionEvent(ctx, DatabaseProvisionEvent{Database: tc.name, AttemptID: "a-" + tc.name, Step: tc.step, Status: tc.status}); err != nil {
			t.Fatal(err)
		}
	}
	_ = old.Close()
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	for _, tc := range cases {
		got, err := cur.GetDesiredDatabase(ctx, tc.name)
		if err != nil {
			t.Fatal(err)
		}
		if got.VolumeResolved != tc.wantResolved || got.ExistingVolume != tc.wantChoice {
			t.Errorf("%s: resolved = %v choice = %q, want %v %q", tc.name, got.VolumeResolved, got.ExistingVolume, tc.wantResolved, tc.wantChoice)
		}
	}
}
