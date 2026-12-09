package store

import (
	"testing"
	"time"
)

func TestGrowthSamples(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "pg", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	rows := []GrowthSample{{Schema: "public", Table: "users", SizeBytes: 100}, {Schema: "public", Table: "users", IndexName: "users_pkey", SizeBytes: 10}}
	if err := db.SaveGrowthPass(ctx, "pg", t0, rows); err != nil {
		t.Fatal(err)
	}
	rows[0].SizeBytes = 200
	if err := db.SaveGrowthPass(ctx, "pg", t0.Add(24*time.Hour), rows); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListGrowth(ctx, "pg", t0, 100)
	if err != nil || len(got) != 4 || got[0].SizeBytes != 10 && got[0].SizeBytes != 100 {
		t.Fatalf("ListGrowth = %+v, %v", got, err)
	}
	if n, err := db.PruneGrowth(ctx, t0.Add(time.Hour)); err != nil || n != 2 {
		t.Fatalf("PruneGrowth = %d, %v", n, err)
	}
	if got, _ := db.ListGrowth(ctx, "pg", t0, 100); len(got) != 2 {
		t.Fatalf("after prune = %+v", got)
	}
	if got, err := db.ListGrowth(ctx, "pg", t0, 1); err != nil || len(got) != 2 || got[0].SizeBytes == 0 || !got[0].SampledAt.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("newest pass only = %+v, %v", got, err)
	}
	if at, ok, err := db.NewestGrowthAt(ctx); err != nil || !ok || !at.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("NewestGrowthAt = %v %v %v", at, ok, err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "pg"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.ListGrowth(ctx, "pg", t0, 100); len(got) != 0 {
		t.Fatalf("cascade left %+v", got)
	}
}
