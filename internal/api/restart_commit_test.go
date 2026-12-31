package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRestartAttemptKeepsCommitOfSameImage(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_build", ServiceName: "web", Image: "web:abc", CommitSHA: "abc", Branch: "main", CommitMessage: "fix", Author: "dana",
		Source: store.DeployAttemptSourceGitPush, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	svc := store.DesiredService{Name: "web", Image: "web:abc", Port: 80}
	latest := func() store.DeployAttempt {
		t.Helper()
		rows, err := db.ListDeployAttempts(ctx, "web")
		if err != nil || len(rows) == 0 {
			t.Fatalf("attempts = %v, err = %v", rows, err)
		}
		return rows[0]
	}
	// Twice, so a restart of a restart still finds it.
	for range 2 {
		rt.recordInstantDeployAttempt(ctx, svc, svc.Image, store.DeployAttemptSourceRestart)
		if a := latest(); a.CommitSHA != "abc" || a.Branch != "main" || a.CommitMessage != "fix" || a.Author != "dana" {
			t.Fatalf("restart attempt = %+v, want the build's commit", a)
		}
	}
	rt.recordInstantDeployAttempt(ctx, svc, "web:other", store.DeployAttemptSourceStart)
	if a := latest(); a.CommitSHA != "" {
		t.Fatalf("another image got commit %q", a.CommitSHA)
	}
}

func TestGitSourceRestoreHintIsARealCommand(t *testing.T) {
	rt, _ := newTestRouter(t)
	if got := rt.undoFixCommand(undoGitSource, "web"); !strings.HasSuffix(got, " apps git-source set web --repo <repo-url> --deploy") {
		t.Fatalf("hint = %q", got)
	}
}
