package store

import (
	"context"
	"testing"
	"time"
)

func TestListFailedDeployAttempts(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, a := range []struct {
		id, app, source, status string
		hours                   int
	}{
		{"old", "web", DeployAttemptSourceImage, DeployAttemptStatusFailed, -48},
		{"first", "web", DeployAttemptSourceImage, DeployAttemptStatusFailed, 1},
		{"second", "api", DeployAttemptSourceImage, DeployAttemptStatusFailed, 2},
		{"ok", "web", DeployAttemptSourceImage, DeployAttemptStatusSucceeded, 3},
		{"restart", "web", DeployAttemptSourceRestart, DeployAttemptStatusFailed, 4},
		{"other", "db", DeployAttemptSourceImage, DeployAttemptStatusFailed, 5},
	} {
		if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: a.id, ServiceName: a.app, Source: a.source, Status: a.status, StartedAt: base.Add(time.Duration(a.hours) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}

	got, more, err := db.ListFailedDeployAttempts(ctx, []string{"web", "api"}, base, 5)
	if err != nil || more || len(got) != 2 || got[0].ID != "second" || got[1].ID != "first" {
		t.Errorf("got %+v more=%v err=%v, want second then first", got, more, err)
	}
	got, more, err = db.ListFailedDeployAttempts(ctx, []string{"web", "api"}, base, 1)
	if err != nil || !more || len(got) != 1 || got[0].ID != "second" {
		t.Errorf("limit 1: got %+v more=%v err=%v", got, more, err)
	}
	if got, more, err = db.ListFailedDeployAttempts(ctx, nil, base, 5); err != nil || more || len(got) != 0 {
		t.Errorf("no apps: got %+v more=%v err=%v", got, more, err)
	}
}
