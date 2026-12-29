package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestAgentHoldReleaseIsPlanStaleWhenTheAppMoved(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	ctx := context.Background()
	target := "/api/v1/apps/devapp/deploys"
	h := holdFor(t, rt, token, target, `{}`)
	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", r.Code, r.Body.String())
	}
	svc, err := db.GetDesiredService(ctx, "devapp")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image, svc.Env = "img:v2", map[string]string{"A": "1"}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}

	got := gateDo(rt, "POST", target, token, `{}`)
	var stale planStaleResponse
	if got.Code != http.StatusConflict || json.Unmarshal(got.Body.Bytes(), &stale) != nil || stale.Code != "plan_stale" {
		t.Fatalf("release after change = %d %s, want 409 plan_stale", got.Code, got.Body.String())
	}
	if !slices.Equal(stale.Moved, []string{"env", "image"}) || stale.ApprovalID == "" || stale.ApprovalID == h.ApprovalID {
		t.Fatalf("stale = %+v, want env and image moved and a new approval", stale)
	}
	old, err := db.GetDeployApproval(ctx, h.ApprovalID)
	if err != nil || old.Status != store.DeployApprovalStatusExpired || old.HeldUsedAt != "" {
		t.Fatalf("old approval = %+v, %v, want expired and unused", old, err)
	}

	// The new approval covers the new state and releases once.
	if r := approveHold(t, rt, admin, stale.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("second approve = %d %s", r.Code, r.Body.String())
	}
	if r := gateDo(rt, "POST", target, token, `{}`); strings.Contains(r.Body.String(), `"held"`) || strings.Contains(r.Body.String(), "plan_stale") {
		t.Fatalf("release of the new approval blocked: %d %s", r.Code, r.Body.String())
	}
	if used, err := db.GetDeployApproval(ctx, stale.ApprovalID); err != nil || used.HeldUsedAt == "" {
		t.Fatalf("new approval = %+v, %v, want used", used, err)
	}
}

func TestHeldStateMoved(t *testing.T) {
	a, err := encodeHeldState(nil, map[string]any{"image": "v1", "env": map[string]string{"A": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := encodeHeldState(nil, map[string]any{"image": "v2", "env": map[string]string{"A": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		held, now string
		want      []string
	}{
		"same":         {a, a, nil},
		"image":        {a, b, []string{"image"}},
		"not recorded": {"", a, []string{"state was not recorded"}},
	} {
		if got := heldStateMoved(tc.held, tc.now); !slices.Equal(got, tc.want) {
			t.Errorf("%s: moved = %v, want %v", name, got, tc.want)
		}
	}
}

func TestAgentHoldStateCoversMoreThanTheService(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	state := func(name string) string {
		t.Helper()
		got, err := rt.agentHoldState(ctx, agentRequest{ResourceKind: "app", ResourceName: name})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "solo", Image: "img:v1", Port: 3000}))
	before := state("solo")
	must(db.SaveGitSource(ctx, store.GitSource{ServiceName: "solo", RepoURL: "https://example.com/a.git", Branch: "main"}))
	if got := heldStateMoved(before, state("solo")); !slices.Equal(got, []string{"git source"}) {
		t.Errorf("git source: moved = %v", got)
	}
	before = state("solo")
	must(db.SaveServiceProcesses(ctx, "solo", "img:v1", map[string]spec.Process{"worker": {}}))
	if got := heldStateMoved(before, state("solo")); !slices.Equal(got, []string{"processes"}) {
		t.Errorf("processes: moved = %v", got)
	}

	must(db.SaveApp(ctx, store.App{ID: "stack", Name: "stack", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}))
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "stack-web", AppID: "stack", Image: "img:v1", Port: 3000}))
	before = state("stack")
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "stack-web", AppID: "stack", Image: "img:v2", Port: 3000}))
	if got := heldStateMoved(before, state("stack")); !slices.Equal(got, []string{"stack-web image"}) {
		t.Errorf("stack member: moved = %v", got)
	}
	before = state("stack")
	_, err := db.AddComposeRevision(ctx, store.ComposeRevision{AppID: "stack", Compose: "services: {}"})
	must(err)
	if got := heldStateMoved(before, state("stack")); !slices.Equal(got, []string{"compose file"}) {
		t.Errorf("compose revision: moved = %v", got)
	}
}

func TestAgentHoldApproveRefusesAMovedApp(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	ctx := context.Background()
	h := holdFor(t, rt, token, "/api/v1/apps/devapp/deploys", `{}`)
	svc, err := db.GetDesiredService(ctx, "devapp")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image = "img:v2"
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	r := approveHold(t, rt, admin, h.ApprovalID)
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "plan_stale") {
		t.Fatalf("approve after change = %d %s, want 409 plan_stale", r.Code, r.Body.String())
	}
	a, err := db.GetDeployApproval(ctx, h.ApprovalID)
	if err != nil || a.Status != store.DeployApprovalStatusExpired || a.DecidedAt == "" {
		t.Fatalf("hold = %+v, %v, want expired", a, err)
	}
}

func TestAgentHoldUnreadableStateIsAConflict(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "devapp")
	if err != nil {
		t.Fatal(err)
	}
	svc.SecretEnv = []store.SecretEnvRef{{Name: "API_KEY"}}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	rt.secrets = nil
	r := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`)
	if r.Code != http.StatusConflict || len(heldApprovals(t, db)) != 0 {
		t.Fatalf("unreadable state = %d %s, want 409 and no hold", r.Code, r.Body.String())
	}
}

func TestRetireStaleAgentHoldRecordsWhen(t *testing.T) {
	_, db := newTestRouter(t)
	ctx := context.Background()
	const now = "2030-01-01T00:00:00Z"
	if err := db.SaveDeployApproval(ctx, store.DeployApproval{
		ID: "apr_stale", ServiceName: "a", Action: store.DeployApprovalActionAgentHold, Status: store.DeployApprovalStatusApproved,
		CreatedAt: now, ExpiresAt: "2031-01-01T00:00:00Z", HeldAgentID: "agent", HeldRequestHash: "hash", HeldState: "old",
	}); err != nil {
		t.Fatal(err)
	}
	if id, _, err := db.RetireStaleAgentHold(ctx, "agent", "hash", "new", now); err != nil || id != "apr_stale" {
		t.Fatalf("retire = %q, %v", id, err)
	}
	if a, err := db.GetDeployApproval(ctx, "apr_stale"); err != nil || a.DecidedAt != now {
		t.Fatalf("decided_at = %q, %v, want %s", a.DecidedAt, err, now)
	}
}

func TestEncodeHeldStateIsKeyed(t *testing.T) {
	parts := map[string]any{"env": "v"}
	plain, err := encodeHeldState(nil, parts)
	if err != nil {
		t.Fatal(err)
	}
	keyed, err := encodeHeldState([]byte("k"), parts)
	if err != nil || keyed == plain {
		t.Fatalf("keyed = %s, %v, want a different digest", keyed, err)
	}
}

func TestAgentHoldStateCoversInheritedAndSavedVariables(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mk, err := secrets.GenerateMasterKey()
	must(err)
	rt.secrets = secrets.NewManager(db, mk)
	state := func(name string) string {
		t.Helper()
		got, err := rt.agentHoldState(ctx, agentRequest{ResourceKind: "app", ResourceName: name})
		must(err)
		return got
	}

	must(db.SaveProject(ctx, store.Project{ID: "proj_held", Name: "held"}))
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "solo", Image: "img:v1", Port: 3000}))
	must(db.UpdateServiceProject(ctx, "solo", "proj_held"))
	before := state("solo")
	must(db.SetProjectEnvVars(ctx, "proj_held", map[string]string{"SHARED": "1"}))
	if got := heldStateMoved(before, state("solo")); !slices.Equal(got, []string{"shared env"}) {
		t.Errorf("project env: moved = %v", got)
	}

	rev, err := db.AddComposeRevision(ctx, store.ComposeRevision{AppID: "solo", Compose: "services: {}"})
	must(err)
	rt.saveComposeVariables(ctx, "solo", rev, map[string]string{"TAG": "v1"})
	before = state("solo")
	rt.saveComposeVariables(ctx, "solo", rev, map[string]string{"TAG": "v2"})
	if got := heldStateMoved(before, state("solo")); !slices.Equal(got, []string{"compose variables"}) {
		t.Errorf("saved variables: moved = %v", got)
	}

	// Saved values that cannot be opened must refuse, not count as unchanged.
	other, err := secrets.GenerateMasterKey()
	must(err)
	rt.secrets = secrets.NewManager(db, other)
	if _, err := rt.agentHoldState(ctx, agentRequest{ResourceKind: "app", ResourceName: "solo"}); !errors.Is(err, errHeldStateUnreadable) {
		t.Errorf("unreadable variables: err = %v", err)
	}
}
