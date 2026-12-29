package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/store"
)

func TestRecoverInterruptedDeploysWritesResumeStep(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "lr.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, a := range []store.DeployAttempt{
		{ID: "dep_build", ServiceName: "web", Image: "web:new"},
		{ID: "dep_cut", ServiceName: "api", Image: "api:new"},
	} {
		a.Status, a.StartedAt = store.DeployAttemptStatusRunning, time.Now().Add(-time.Minute)
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatalf("seed %s: %v", a.ID, err)
		}
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "api", Image: "api:new", Port: 80}); err != nil {
		t.Fatalf("seed desired: %v", err)
	}

	recoverInterruptedDeploys(ctx, db, slog.New(slog.NewTextHandler(io.Discard, nil)))

	for id, want := range map[string]string{"dep_build": deploytrace.ResumeStopped, "dep_cut": deploytrace.ResumeContinued} {
		steps, err := db.ListDeployTraceSteps(ctx, id)
		if err != nil {
			t.Fatalf("list %s: %v", id, err)
		}
		if len(steps) != 1 || steps[0].Step != deploytrace.StepResume || steps[0].Reason != want {
			t.Errorf("%s steps = %+v, want one resume step with reason %q", id, steps, want)
		}
	}
}
