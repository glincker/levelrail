package store

import (
	"context"
	"testing"
)

func TestEnvironmentDefaults_RoundTripAndApply(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedTestProject(t, db)
	if err := db.SaveEnvironment(ctx, Environment{ID: "env_a", ProjectID: "proj_1", Name: "a", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetEnvironmentDefaults(ctx, "env_a")
	if err != nil || !got.IsZero() {
		t.Fatalf("empty defaults = %+v, %v", got, err)
	}
	want := EnvironmentDefaults{EnvironmentID: "env_a", MemoryBytes: 512 << 20, NanoCPUs: 1e9}
	if err := db.SetEnvironmentDefaults(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetEnvironmentDefaults(ctx, "env_a")
	if got.MemoryBytes != want.MemoryBytes {
		t.Fatalf("round trip = %+v", got)
	}
	explicit := got.ApplyTo(&ServiceResources{MemoryBytes: 64 << 20})
	if explicit.MemoryBytes != 64<<20 || explicit.NanoCPUs != 1e9 {
		t.Errorf("explicit must win, missing fields filled: %+v", explicit)
	}
	if got.ApplyTo(nil).MemoryBytes != 512<<20 {
		t.Error("nil resources inherit the defaults")
	}
	if err := db.SetEnvironmentDefaults(ctx, EnvironmentDefaults{EnvironmentID: "env_a"}); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.GetEnvironmentDefaults(ctx, "env_a"); !got.IsZero() {
		t.Error("an all zero set removes the row")
	}
}
