package store

import (
	"context"
	"testing"
)

func TestListLatestMajorUpgrades(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, u := range []MajorUpgrade{
		{ID: "mu_1", DatabaseName: "main", FromVersion: "15", ToVersion: "16", StartedAt: "2026-12-01T00:00:00Z"},
		{ID: "mu_2", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-12-02T00:00:00Z"},
		{ID: "mu_3", DatabaseName: "other", FromVersion: "16", ToVersion: "17", StartedAt: "2026-12-01T00:00:00Z"},
	} {
		if err := db.StartMajorUpgrade(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishMajorUpgrade(ctx, u.ID, BackupStatusFailed, "boom", u.StartedAt); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListLatestMajorUpgrades(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "mu_2" || got[1].ID != "mu_3" {
		t.Fatalf("latest = %+v, want mu_2 and mu_3", got)
	}
}
