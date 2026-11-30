package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// TestImportBundleReplaceProtected checks a replacing import cannot redeploy
// an app in a protected environment.
func TestImportBundleReplaceProtected(t *testing.T) {
	t.Parallel()
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		rec := httptest.NewRecorder()
		path := "/api/v1/apps/import-bundle?name=web&replace=true&confirm=web"
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, bundleBody(t)))
		refused := rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), protectedGateMsg)
		if refused != protected {
			t.Errorf("protected=%v: status = %d body = %s", protected, rec.Code, rec.Body.String())
		}
		if protected {
			if _, err := db.GetDesiredService(context.Background(), "web-web"); err == nil {
				t.Errorf("refused import still saved a service")
			}
		}
	}
}

// TestBulkMoveToProjectProtected checks a bulk project move, which clears the
// environment, skips an app in a protected environment.
func TestBulkMoveToProjectProtected(t *testing.T) {
	t.Parallel()
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		if err := db.SaveProject(context.Background(), store.Project{ID: "proj_2", Name: "other", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		body := `{"action":"move-to-project","names":["web"],"value":"proj_2"}`
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/bulk", body))
		var resp bulkAppsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Results) != 1 {
			t.Fatalf("protected=%v: status %d decode %v: %s", protected, rec.Code, err, rec.Body.String())
		}
		want := bulkStatusOK
		if protected {
			want = bulkStatusSkipped
		}
		if got := resp.Results[0].Status; got != want {
			t.Errorf("protected=%v: status = %q (%s), want %q", protected, got, resp.Results[0].Message, want)
		}
		svc, err := db.GetDesiredService(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		if protected && (svc.EnvironmentID != "env_prod" || svc.ProjectID == "proj_2") {
			t.Errorf("protected app moved: env %q project %q", svc.EnvironmentID, svc.ProjectID)
		}
	}
}

// TestComposeDeployProtectedHeld checks a compose deploy into a protected
// environment becomes a pending approval instead of a write or a dead end.
func TestComposeDeployProtectedHeld(t *testing.T) {
	t.Parallel()
	compose := "services:\n  api:\n    image: levelrail/api:2\n"
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		rt.deploySafety = db
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/compose", compose))
		held := rec.Code == http.StatusAccepted && strings.Contains(rec.Body.String(), "awaits approval")
		if held != protected {
			t.Errorf("protected=%v: status = %d body = %s", protected, rec.Code, rec.Body.String())
		}
		if !protected {
			continue
		}
		if _, err := db.GetDesiredService(context.Background(), "web-api"); err == nil {
			t.Errorf("held compose deploy saved a service before approval")
		}
		approvals, err := db.ListDeployApprovals(context.Background(), "", "web")
		if err != nil || len(approvals) != 1 || approvals[0].Action != store.DeployApprovalActionReplay {
			t.Fatalf("approvals = %+v, %v; want one pending replay", approvals, err)
		}
		// The approved replay deploys exactly the held file.
		req, ok := rt.heldRequestOf(context.Background(), approvals[0].HeldAttemptID)
		if !ok || req.Kind != deploy.HeldKindCompose {
			t.Fatalf("held request = %+v, %v", req, ok)
		}
		if err := rt.ReleaseHandlers()[req.Kind](context.Background(), store.DeployAttempt{ID: approvals[0].HeldAttemptID, ServiceName: "web"}, req); err != nil {
			t.Fatalf("replay: %v", err)
		}
		if svc, err := db.GetDesiredService(context.Background(), "web-api"); err != nil || svc.Image != "levelrail/api:2" {
			t.Errorf("replayed service = %+v, %v", svc, err)
		}
	}
}
