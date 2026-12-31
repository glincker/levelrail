package store

import (
	"context"
	"reflect"
	"testing"
)

func TestLatestBackupsForDatabasesPicksNewest(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	for _, r := range [][3]string{{"b1", "pg", "2026-01-01T00:00:00Z"}, {"b2", "pg", "2026-02-01T00:00:00Z"}, {"b3", "my", "2026-01-05T00:00:00Z"}} {
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: r[0], TargetID: target.ID, DatabaseName: r[1], StartedAt: r[2]}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.LatestBackupsForDatabases(ctx, []string{"pg", "my", "none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["pg"].ID != "b2" || got["my"].ID != "b3" {
		t.Fatalf("got %+v", got)
	}
}

func TestListServicesByAppsMatchesPerApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ids := []string{"one", "two", "none"}
	for _, id := range ids[:2] {
		if err := db.SaveApp(ctx, App{ID: id, Name: id, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{id + "-web", id + "-db", id + "-depabc"} {
			if err := db.SaveDesiredService(ctx, DesiredService{Name: name, AppID: id, Image: "nginx:1", Port: 80}); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.SaveDeployURL(ctx, DeployURL{ServiceName: id + "-depabc", AppName: id, AttemptID: "dep_" + id, Host: id + ".example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListServicesByApps(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		want, err := db.ListServicesByApp(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[id], want) {
			t.Errorf("%s: got %+v, want %+v", id, got[id], want)
		}
	}
}
