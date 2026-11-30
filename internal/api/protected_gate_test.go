package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const protectedGateMsg = "this app is in a protected environment"

// TestDirectDeployRoutesProtectedEnvironment checks every deploy-capable route
// outside /deploys refuses an app in a protected environment and lets others through.
func TestDirectDeployRoutesProtectedEnvironment(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, method, path, body string
		// unprotectedOK is the status a non-protected app must get; 0 only asserts the gate stayed out of the way.
		unprotectedOK int
	}{
		{"update image", http.MethodPut, "/api/v1/apps/web", `{"image":"levelrail/web:2"}`, http.StatusOK},
		{"manual build", http.MethodPost, "/api/v1/apps/web/builds", `{}`, 0},
		{"deploy spec", http.MethodPost, "/api/v1/apps/web/deploy-spec", `{}`, 0},
		{"compose redeploy", http.MethodPost, "/api/v1/apps/web/compose/redeploy", `{}`, 0},
		{"template upgrade", http.MethodPost, "/api/v1/apps/web/template-upgrade", `{}`, 0},
		{"update command", http.MethodPut, "/api/v1/apps/web", `{"command":["sh","-c","true"]}`, http.StatusOK},
		{"update env", http.MethodPut, "/api/v1/apps/web", `{"env":{"MODE":"debug"}}`, http.StatusOK},
		{"canary start", http.MethodPost, "/api/v1/apps/web/canary", `{}`, 0},
	}
	for _, tc := range cases {
		for _, protected := range []bool{true, false} {
			rt, db, cookie := newProtectedGateRouter(t, protected)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, tc.method, tc.path, tc.body))
			refused := rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), protectedGateMsg)
			if protected && !refused {
				t.Errorf("%s protected: status = %d body = %s, want the approval refusal", tc.name, rec.Code, rec.Body.String())
			}
			if !protected && refused {
				t.Errorf("%s unprotected: refused by the protected gate", tc.name)
			}
			if !protected && tc.unprotectedOK != 0 && rec.Code != tc.unprotectedOK {
				t.Errorf("%s unprotected: status = %d body = %s", tc.name, rec.Code, rec.Body.String())
			}
			if protected {
				if svc, err := db.GetDesiredService(context.Background(), "web"); err != nil || svc.Image != "levelrail/web:1" {
					t.Errorf("%s protected: desired image changed or lost: %v", tc.name, err)
				}
			}
		}
	}
}

// TestBulkSetEnvironmentProtected checks bulk set-environment skips a move out
// of a protected environment and still moves an unprotected app.
func TestBulkSetEnvironmentProtected(t *testing.T) {
	t.Parallel()
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		body := `{"action":"set-environment","names":["web"],"value":""}`
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/bulk", body))
		if rec.Code != http.StatusOK && rec.Code != http.StatusMultiStatus {
			t.Fatalf("protected=%v: status = %d body = %s", protected, rec.Code, rec.Body.String())
		}
		var resp bulkAppsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Results) != 1 {
			t.Fatalf("protected=%v: decode %v: %s", protected, err, rec.Body.String())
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
		if protected && svc.EnvironmentID != "env_prod" {
			t.Errorf("protected app left its environment: %q", svc.EnvironmentID)
		}
	}
}

func newProtectedGateRouter(t *testing.T, protected bool) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.builder = &fakeBuilder{tag: "img:sha"}
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: protected, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}
