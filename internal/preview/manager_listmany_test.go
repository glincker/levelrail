package preview

import (
	"context"
	"testing"
	"time"
)

func TestSQLStore_ListPreviewRecordsMany(t *testing.T) {
	s, _ := openSQLStore(t)
	ctx := context.Background()
	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	for i, app := range []string{"web", "api", "db"} {
		r := Record{DeploymentID: "dep_" + app, App: app, Path: "/", Status: StatusOK, CapturedAt: base.Add(time.Duration(i) * time.Hour)}
		if err := s.UpsertPreviewRecord(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListPreviewRecordsMany(ctx, []string{"web", "db"})
	if err != nil || len(got) != 2 || got[0].App != "db" || got[1].App != "web" {
		t.Fatalf("got %+v err %v, want db then web", got, err)
	}
	if none, _ := s.ListPreviewRecordsMany(ctx, nil); len(none) != 0 {
		t.Fatalf("empty apps = %+v", none)
	}
}
