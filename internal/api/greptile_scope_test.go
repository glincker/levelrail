package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/store"
)

func putScopePolicy(t *testing.T, rt *Router, cookie *http.Cookie, scope, id, rules string) {
	t.Helper()
	rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/"+scope+"/"+id, `{"rules":`+rules+`}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("put %s policy = %d %s", scope, rec.Code, rec.Body)
	}
}

func seedScopeProject(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_s", Name: "shop", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"env_strict", "env_relaxed"} {
		if err := db.SaveEnvironment(ctx, store.Environment{ID: id, ProjectID: "proj_s", Name: id, CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
}

// The clone lands in the destination environment, so that environment's rules decide.
func TestCloneApp_EvaluatesDestinationEnvironment(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "src", Image: "nginx:latest", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "src", "proj_s"); err != nil {
		t.Fatal(err)
	}
	putScopePolicy(t, rt, cookie, "environment", "env_strict", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/src/clone", `{"new_name":"c1","environment_id":"env_strict"}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("clone into enforcing environment = %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/src/clone", `{"new_name":"c2","environment_id":"env_relaxed"}`)); rec.Code != http.StatusCreated {
		t.Fatalf("clone into unruled environment = %d %s", rec.Code, rec.Body)
	}
}

// A destination that relaxes an org rule must not be blocked by the org rule.
func TestCloneApp_DestinationRelaxesOrgRule(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "src", Image: "nginx:latest", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "src", "proj_s"); err != nil {
		t.Fatal(err)
	}
	putScopePolicy(t, rt, cookie, "org", "org", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	putScopePolicy(t, rt, cookie, "environment", "env_relaxed", `{"forbid_latest_tag":{"mode":"off"}}`)
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/src/clone", `{"new_name":"c1","environment_id":"env_relaxed"}`)); rec.Code != http.StatusCreated {
		t.Fatalf("clone into relaxing environment = %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/src/clone", `{"new_name":"c2","environment_id":"env_strict"}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("clone into org ruled environment = %d %s", rec.Code, rec.Body)
	}
}

// Import resolves the destination by name, so its project and environment rules apply.
func TestImportPolicyCandidates_CarryDestinationScope(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	rt.projects, rt.environments = db, db
	putScopePolicy(t, rt, cookie, "environment", "env_strict", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	plan := func(env string) []platformimport.AppPlan {
		return []platformimport.AppPlan{{Name: "imp", Image: "nginx:latest", Port: 80, Project: "shop", Environment: env}}
	}
	cands := rt.importPolicyCandidates(context.Background(), plan("env_strict"))
	if len(cands) != 1 || cands[0].ProjectID != "proj_s" || cands[0].EnvironmentID != "env_strict" {
		t.Fatalf("candidates = %+v", cands)
	}
	rec := httptest.NewRecorder()
	if rt.policyGateNewApps(rec, httptest.NewRequest(http.MethodPost, "/", nil), cands) || rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("enforcing destination = %d, want 422", rec.Code)
	}
	rec = httptest.NewRecorder()
	cands = rt.importPolicyCandidates(context.Background(), plan("env_relaxed"))
	if !rt.policyGateNewApps(rec, httptest.NewRequest(http.MethodPost, "/", nil), cands) {
		t.Fatalf("unruled destination blocked: %d %s", rec.Code, rec.Body)
	}
}

// A template install passes its project, so project rules gate the services it adds.
func TestComposePolicyGate_TemplateInstallUsesProjectScope(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	putScopePolicy(t, rt, cookie, "project", "proj_s", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	svc := []store.DesiredService{{Name: "tpl-web", Image: "nginx:latest", Port: 80}}
	opts := composeDeployOpts{source: store.ComposeRevisionSourceTemplate, projectID: "proj_s"}
	rec := httptest.NewRecorder()
	if rt.composePolicyGate(rec, httptest.NewRequest(http.MethodPost, "/", nil), nil, svc, opts) || rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("project rule on install = %d, want 422", rec.Code)
	}
	opts.projectID = ""
	rec = httptest.NewRecorder()
	if !rt.composePolicyGate(rec, httptest.NewRequest(http.MethodPost, "/", nil), nil, svc, opts) {
		t.Fatalf("install without project blocked: %d %s", rec.Code, rec.Body)
	}
}

// Compose translation drops the attachment, so the saved one must reach the backup rule.
func TestComposePolicyGate_SavedAttachmentRequiresDatabaseBackup(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	putScopePolicy(t, rt, cookie, "org", "org", `{"require_recent_backup":{"mode":"enforce"}}`)
	prev := []store.DesiredService{{Name: "api", Image: "nginx:1", Port: 80, DatabaseAttachment: &store.DatabaseAttachment{DatabaseName: "pg"}}}
	next := []store.DesiredService{{Name: "api", Image: "nginx:2", Port: 80}}
	rec := httptest.NewRecorder()
	if rt.composePolicyGate(rec, httptest.NewRequest(http.MethodPost, "/", nil), prev, next, composeDeployOpts{}) || rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("image change with attached database and no backup = %d, want 422", rec.Code)
	}
	plain := []store.DesiredService{{Name: "api", Image: "nginx:1", Port: 80}}
	rec = httptest.NewRecorder()
	if !rt.composePolicyGate(rec, httptest.NewRequest(http.MethodPost, "/", nil), plain, next, composeDeployOpts{}) {
		t.Fatalf("no data app blocked: %d %s", rec.Code, rec.Body)
	}
}

// The image update request carries no data, so saved volumes decide the backup rule.
func TestUpdateApp_ImageChangeCarriesSavedVolumes(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "data-app", Image: "nginx:1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: "app-data-app-vol", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	putScopePolicy(t, rt, cookie, "org", "org", `{"require_recent_backup":{"mode":"enforce"}}`)
	rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/data-app", `{"image":"nginx:2"}`))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("image update on a data app without backup = %d %s", rec.Code, rec.Body)
	}
}

func TestProjectRestoreSlot_PerProject(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.projectRestorePoints, rt.projects = db, db
	for _, p := range []store.Project{{ID: "prj_a", Name: "alpha"}, {ID: "prj_b", Name: "beta"}} {
		p.CreatedAt = "2026-09-01T00:00:00Z"
		if err := db.SaveProject(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for i, rp := range []struct{ id, project string }{{"rp_a1", "prj_a"}, {"rp_a2", "prj_a"}, {"rp_b1", "prj_b"}} {
		pt := store.ProjectRestorePoint{ID: rp.id, ProjectID: rp.project, Status: store.RestorePointReady, CreatedAt: "2026-12-11T00:00:0" + string(rune('1'+i)) + "Z"}
		if err := db.CreateProjectRestorePoint(ctx, pt); err != nil {
			t.Fatal(err)
		}
	}
	restore := func(project, id, name string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/"+project+"/restore-points/"+id+"/restore", `{"confirm":"`+name+`"}`))
	}
	// A slot held for alpha refuses a second restore there and leaves beta untouched.
	projectRestoreSlots.Store("prj_a", struct{}{})
	if rec := restore("prj_a", "rp_a1", "alpha"); rec.Code != http.StatusConflict {
		t.Fatalf("second restore on the same project = %d %s", rec.Code, rec.Body)
	}
	if _, held := projectRestoreSlots.Load("prj_b"); held {
		t.Fatal("alpha slot leaked into beta")
	}
	projectRestoreSlots.Delete("prj_a")

	// Another point still shown as running also refuses, and the slot is released.
	if err := db.SetProjectRestorePointRestore(ctx, "rp_a2", store.RestorePointRunning, ""); err != nil {
		t.Fatal(err)
	}
	if rec := restore("prj_a", "rp_a1", "alpha"); rec.Code != http.StatusConflict {
		t.Fatalf("restore beside a running point = %d %s", rec.Code, rec.Body)
	}
	if _, held := projectRestoreSlots.Load("prj_a"); held {
		t.Fatal("refused restore kept the slot")
	}
	if rt.otherRestoreRunning(ctx, "prj_b", "rp_b1") {
		t.Fatal("a running restore on alpha must not block beta")
	}
	if !rt.otherRestoreRunning(ctx, "prj_a", "rp_a1") {
		t.Fatal("running point on the same project must be seen")
	}
}
