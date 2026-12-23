package store

import (
	"context"
	"testing"
)

func TestLatestSuccessfulDeploysOrderingAndScope(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	rows := []struct{ id, svc, status, finished string }{
		// Text MAX would pick the whole second over its later fraction ('Z' sorts after '.').
		{"a1", "web", DeployAttemptStatusSucceeded, "2026-12-17T10:00:05Z"},
		{"a2", "web", DeployAttemptStatusSucceeded, "2026-12-17T10:00:05.5Z"},
		{"a3", "api", DeployAttemptStatusSucceeded, "not a time"},
		{"a4", "api", DeployAttemptStatusSucceeded, "2026-12-17T09:00:00Z"},
		{"a5", "other", DeployAttemptStatusSucceeded, "2026-12-17T09:00:00Z"},
	}
	for _, r := range rows {
		if _, err := db.ExecContext(ctx, `INSERT INTO deploy_attempts (id, service_name, image, status, started_at, finished_at) VALUES (?, ?, 'img', ?, ?, ?)`,
			r.id, r.svc, r.status, r.finished, r.finished); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.LatestSuccessfulDeploys(ctx, []string{"web", "api"})
	if err != nil {
		t.Fatal(err)
	}
	if got["web"].Nanosecond() != 500_000_000 {
		t.Fatalf("web = %v, want the .5s attempt", got["web"])
	}
	if got["api"].Hour() != 9 {
		t.Fatalf("a bad row hid api: %v", got)
	}
	if _, ok := got["other"]; ok || len(got) != 2 {
		t.Fatalf("out of scope service returned: %v", got)
	}
}
