package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// validateProjectID folds the project access check in, so a caller denied on a project must not place a template install in it.
func TestTemplateInstall_DeniedProjectRefused(t *testing.T) {
	f := newTeamFixture(t)
	u := storeUserWithAbilitiesForTest(t, f.db, "tpl-denied@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	attachTestPolicy(t, f.db, "deny-proj-b", "Deny", "*", "project:"+projB, store.PrincipalTypeUser, u.ID)
	cookie := sessionCookieForTest(t, f.rt, u.ID)
	code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/service-templates/opensearch/install",
		`{"name":"tpl-cross","project_id":"`+projB+`"}`, withCookie(cookie))
	if code != http.StatusBadRequest {
		t.Fatalf("install into a denied project = %d %s, want 400 unknown project_id", code, body)
	}
	if _, err := f.db.GetAppByName(context.Background(), "tpl-cross"); err == nil {
		t.Fatalf("app tpl-cross was created in a denied project")
	}
}

// Static promote must be refused in a protected environment, like a static build.
func TestStaticPromote_ProtectedEnvironmentRefused(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	admin := loginTestSession(t, f.rt, f.db)
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_prot_static", ProjectID: projA, Name: "production", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetServiceEnvironment(ctx, appA, "env_prot_static"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_static_old", ServiceName: appA, Image: "static",
		Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded,
		DigestReason: store.DigestReasonStaticTree, StartedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/static-sites/"+appA+"/deploys/dep_static_old/promote", "",
		withCookie(admin))
	if code != http.StatusConflict {
		t.Fatalf("static promote in a protected environment = %d %s, want 409", code, body)
	}
}

// A split promote must respect protection and freezes that began after the split started.
func TestSplitPromote_RefusedWhenProtectedOrFrozen(t *testing.T) {
	const body = `{"variant":"dep_x"}`
	rt, _, requester, _ := newProtectedSafetyRouter(t, nil)
	if rec := serve(rt, authedRequest(t, requester, http.MethodPost, "/api/v1/apps/web/split/promote", body)); rec.Code != http.StatusConflict {
		t.Fatalf("protected split promote = %d %s, want 409", rec.Code, rec.Body.String())
	}
	rt, _, cookie := newSafetyRouter(t, nil)
	if put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen())); put.Code != http.StatusOK {
		t.Fatalf("put freeze = %d", put.Code)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/split/promote", body)); rec.Code != http.StatusLocked {
		t.Fatalf("frozen split promote = %d %s, want 423", rec.Code, rec.Body.String())
	}
}

// A rollback refused for a protected environment must not leave a freeze override audit row.
func TestStaticRollback_ProtectedRefusalWritesNoOverrideAudit(t *testing.T) {
	rt, db, requester, _ := newProtectedSafetyRouter(t, nil)
	seedTarget(t, db, store.DeployAttempt{ID: "dep_static_old", Image: "static", DigestReason: store.DigestReasonStaticTree})
	rec := rollbackTo(rt, requester, t, "dep_static_old", `{"override_freeze":true,"override_reason":"hotfix"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("protected static rollback = %d %s, want 409", rec.Code, rec.Body.String())
	}
	rows, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Action: AuditActionDeployFreezeOverride})
	if err != nil || len(rows) != 0 {
		t.Fatalf("override audit rows = %d, %v; want none", len(rows), err)
	}
}
