package api

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func protectGateRig(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := t.Context()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
}

func heldApprovalCount(t *testing.T, db *store.DB) int {
	t.Helper()
	list, err := db.ListDeployApprovals(t.Context(), "", "web")
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestHeldDeployWaitsForCIGateBeforeApproval(t *testing.T) {
	for _, tc := range []struct {
		name, checks string
		want         int
	}{
		{"red commit files no approval", `[{"name":"test","status":"failed"}]`, 0},
		{"green commit is held for approval", `[{"name":"test","status":"success"}]`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_CI_GATE_TIMEOUT", "1s")
			rt, db, fake, _ := gateWebhookRigSafety(t)
			saveGatedGitSource(t, db, gatedPushSource().RepoURL)
			protectGateRig(t, db)
			fake.set(tc.checks)
			stubBranchHead(rt, gateSHA)
			if _, err := rt.triggerGitDeploy(t.Context(), "web", "main", store.DeployAttemptSourceSchedule); err != nil {
				t.Fatal(err)
			}
			if n := heldApprovalCount(t, db); n != 0 {
				t.Fatalf("approval filed before the CI verdict: %d", n)
			}
			waitGateBackground(t, rt)
			if n := heldApprovalCount(t, db); n != tc.want {
				t.Fatalf("approvals = %d, want %d", n, tc.want)
			}
		})
	}
}

func TestFreezeReleaseOfTagHoldPinsTheCommit(t *testing.T) {
	rt, db, _ := newProtectedGateRouter(t, true)
	rt.deploySafety = db
	rt.gitSourceSecrets = newFakeGitSourceSecrets()
	rt.gitSources = db
	if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	req := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: "refs/tags/v1.0.0", CommitLabel: "v1.0.0", Origin: store.DeployAttemptSourceWebhook}
	held := store.DeployAttempt{ID: "att_1", ServiceName: "web", Image: "web:v1", Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusHeld}
	handler := rt.ReleaseHandlers()[deploy.HeldKindGit]

	stubReleaseTag(t, func() (string, error) { return "", errors.New("no such tag") })
	if err := handler(t.Context(), held, req); err == nil {
		t.Fatal("an unpinnable tag was released")
	}
	if n := heldApprovalCount(t, db); n != 0 {
		t.Fatalf("approval filed for a movable tag: %d", n)
	}

	stubReleaseTag(t, func() (string, error) { return gateSHA, nil })
	_ = handler(t.Context(), held, req)
	approvals, err := db.ListDeployApprovals(t.Context(), "", "web")
	if err != nil || len(approvals) != 1 {
		t.Fatalf("approvals = %v, %v", approvals, err)
	}
	stored, ok := rt.heldRequestOf(t.Context(), approvals[0].HeldAttemptID)
	if !ok || stored.CommitSHA != gateSHA || stored.CheckoutRef != gateSHA {
		t.Fatalf("stored request = %+v, %v", stored, ok)
	}
}
