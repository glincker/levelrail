package rehydrate

import (
	"context"
	"testing"
	"time"
)

func TestBuildPlan_EmptyBackupIsNeverRecovered(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	vol := Backup{Kind: KindVolume, App: "web", Volume: "data", Succeeded: true}
	backup := func(id string, age time.Duration, empty bool) Backup {
		b := vol
		b.ID, b.FinishedAt, b.Empty = id, now.Add(-age), empty
		return b
	}
	cases := []struct {
		name       string
		backups    []Backup
		wantReason string
		wantResult string
	}{
		{"all empty", []Backup{backup("new", time.Hour, true)}, ReasonBackupEmpty, ResultNoData},
		{"older one holds files", []Backup{backup("old", 2*time.Hour, false), backup("new", time.Hour, true)}, ReasonNewestBackupEmpty, ResultNotRecovered},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := fakeInventory{vols: []Volume{{App: "web", Name: "data"}}, backups: tc.backups}
			rep, err := BuildPlan(context.Background(), inv, Config{Concurrency: 1}, PlanOptions{}, now)
			if err != nil {
				t.Fatal(err)
			}
			it := rep.Items[0]
			if it.Status != StatusBlocked || it.Reason != tc.wantReason || it.Backup != nil {
				t.Fatalf("item = %+v, want blocked %s with no backup", it, tc.wantReason)
			}
			if got := itemOutcome(it).Result; got != tc.wantResult {
				t.Errorf("result = %s, want %s", got, tc.wantResult)
			}
		})
	}
}
