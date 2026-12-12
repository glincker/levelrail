package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentActionKind_RollbackLockCountsAsDeploy(t *testing.T) {
	got := agentActionKind(agentRequest{Method: http.MethodPost, Pattern: "POST /api/v1/apps/{name}/deploys/{deployId}/rollback-lock"})
	if got != store.AgentActionDeploy {
		t.Fatalf("kind = %q, want deploy", got)
	}
}

func TestComposePolicyGate_RollbackIsExempt(t *testing.T) {
	rt := &Router{}
	svc := []store.DesiredService{{Name: "web", Image: "nginx:1"}}
	if !rt.composePolicyGate(nil, nil, nil, svc, composeDeployOpts{source: store.ComposeRevisionSourceRollback}) {
		t.Fatal("a rollback must not be blocked by deploy policy")
	}
}

func TestDeployPinHeldElsewhere_SharedPin(t *testing.T) {
	_, db := newTestRouter(t)
	ctx := context.Background()
	for _, id := range []string{"rp_a", "rp_b"} {
		if err := db.CreateProjectRestorePoint(ctx, store.ProjectRestorePoint{ID: id, ProjectID: "prj_a", Status: store.RestorePointReady, CreatedAt: "2026-12-11T00:00:0" + id[3:] + "Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveProjectRestorePointItem(ctx, store.ProjectRestorePointItem{PointID: id, Kind: "app", Name: "web", DeployID: "d1", Status: store.RestorePointReady}); err != nil {
			t.Fatal(err)
		}
	}
	rt := &Router{projectRestorePoints: db}
	a := store.ProjectRestorePoint{ID: "rp_a", ProjectID: "prj_a"}
	if !rt.deployPinHeldElsewhere(ctx, a, "web", "d1") {
		t.Fatal("pin shared with rp_b must stay")
	}
	if err := db.DeleteProjectRestorePoint(ctx, "prj_a", "rp_b"); err != nil {
		t.Fatal(err)
	}
	if rt.deployPinHeldElsewhere(ctx, a, "web", "d1") {
		t.Fatal("last reference must release the pin")
	}
}

func TestCurrentDatabaseBackups_DropsEarlierInstance(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.CreateDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16", CreatedAt: "2026-12-11T10:00:00Z"}); err != nil {
		t.Skipf("database fixture: %v", err)
	}
	rt.databases = db
	cur, err := db.GetDesiredDatabase(ctx, "pg")
	if err != nil {
		t.Fatal(err)
	}
	rows := []store.BackupHistory{
		{ID: "old", InstanceID: "old", StartedAt: "2026-12-11T09:00:00Z", Status: store.BackupStatusSucceeded},
		{ID: "cur", InstanceID: cur.InstanceID, StartedAt: "2026-12-11T11:00:00Z", Status: store.BackupStatusSucceeded},
	}
	got := rt.currentDatabaseBackups(ctx, "pg", rows)
	if len(got) != 1 || got[0].ID != "cur" {
		t.Fatalf("kept = %+v, want only the current instance", got)
	}
}
