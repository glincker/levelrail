package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeployNote_SetShowClear(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newTimelineRouter(t)
	saveAttempt(t, db, "att_ok", store.DeployAttemptStatusSucceeded)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	const path = "/api/v1/apps/web/deploys/att_ok/note"
	rec := do(http.MethodPut, path, `{"note":"broke checkout"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"note":"broke checkout"`) {
		t.Fatalf("set = %d %s", rec.Code, rec.Body.String())
	}
	for _, list := range []string{"/api/v1/apps/web/deploy-attempts", "/api/v1/deployments"} {
		if got := do(http.MethodGet, list, ""); !strings.Contains(got.Body.String(), "broke checkout") {
			t.Errorf("GET %s = %d %s, want the note", list, got.Code, got.Body.String())
		}
	}
	if got := do(http.MethodPut, path, `{"note":"two\nlines"}`); got.Code != http.StatusBadRequest {
		t.Errorf("multi line = %d, want 400", got.Code)
	}
	rec = do(http.MethodPut, path, `{"note":""}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"note"`) {
		t.Fatalf("clear = %d %s", rec.Code, rec.Body.String())
	}
}

func TestDeployNote_CrossTeamDenied(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	a := store.DeployAttempt{ID: "att_b", ServiceName: appB, Image: "nginx:1", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}
	if err := f.db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPut, "/api/v1/apps/"+appB+"/deploys/att_b/note", `{"note":"x"}`))
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("note on another team's deploy = %d, want 403 or 404", rec.Code)
	}
	if got, err := f.db.DeployNotes(ctx, []string{"att_b"}); err != nil || len(got) != 0 {
		t.Errorf("a denied note must not be stored: %v, %v", got, err)
	}
}
