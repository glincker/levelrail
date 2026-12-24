package store

import (
	"testing"
	"time"
)

func TestGetReleaseInfo(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	start := time.Now().Add(-time.Hour)
	for i, a := range []DeployAttempt{
		{ID: "build1", Image: "web:aaa", CommitSHA: "aaa", Branch: "main", Source: DeployAttemptSourceWebhook, Status: DeployAttemptStatusSucceeded},
		{ID: "build2", Image: "web:bbb", CommitSHA: "bbb", Branch: "dev", Source: DeployAttemptSourceWebhook, Status: DeployAttemptStatusRunning},
		{ID: "rollback", Image: "web:aaa", Source: DeployAttemptSourceImage, Status: DeployAttemptStatusSucceeded},
		{ID: "restart", Image: "web:aaa", Source: DeployAttemptSourceRestart, Status: DeployAttemptStatusSucceeded},
		{ID: "failed", Image: "web:aaa", CommitSHA: "aaa", Source: DeployAttemptSourceManual, Status: DeployAttemptStatusFailed},
		{ID: "image", Image: "nginx:1", Source: DeployAttemptSourceImage, Status: DeployAttemptStatusSucceeded},
		{ID: "upload", Image: "web:up", CommitSHA: "ccc", Source: DeployAttemptSourceUpload, Status: DeployAttemptStatusSucceeded},
	} {
		a.ServiceName, a.StartedAt = "web", start.Add(time.Duration(i)*time.Minute)
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	// A failed rollout is retried by the reconciler, so it is still the release.
	retried := DeployAttempt{ID: "retried", ServiceName: "web", Image: "web:retry", Source: DeployAttemptSourceImage, Status: DeployAttemptStatusFailed, StartedAt: start}
	if err := db.SaveDeployAttempt(ctx, retried); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET rollout_state = ? WHERE id = ?`, RolloutStateFailed, retried.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, service, image string
		want                 ReleaseInfo
	}{
		{"rollback keeps the build's commit, restart and failure do not count", "web", "web:aaa", ReleaseInfo{"rollback", "aaa", "main"}},
		{"deploy still rolling out", "web", "web:bbb", ReleaseInfo{"build2", "bbb", "dev"}},
		{"plain image has no commit", "web", "nginx:1", ReleaseInfo{DeployID: "image"}},
		{"an upload label is not a commit", "web", "web:up", ReleaseInfo{DeployID: "upload"}},
		{"failed rollout still counts", "web", "web:retry", ReleaseInfo{DeployID: "retried"}},
		{"another app's history is not used", "other", "web:aaa", ReleaseInfo{}},
	} {
		got, err := db.GetReleaseInfo(ctx, tc.service, tc.image)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %+v, %v, want %+v", tc.name, got, err, tc.want)
		}
	}
}
