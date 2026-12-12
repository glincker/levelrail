package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppIaCGitExport(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	prov := &fakeWriteProvider{}
	rt.gitWriteback = fakeWriteConnector{p: prov}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	do := func(target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, target, body))
		return rec
	}
	const route = "/api/v1/apps/web/iac/export"

	if rec := do(route, `{"repo":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad repo: %d", rec.Code)
	}

	rec := do(route, `{"repo":"a/b","path":"missing.txt","drift_only":true}`)
	if rec.Code != http.StatusOK || len(prov.commits) != 0 {
		t.Fatalf("drift only: %d commits=%d %s", rec.Code, len(prov.commits), rec.Body.String())
	}
	var out iacGitExportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Drift.State != "missing" || !out.Changed || !strings.Contains(out.Content, "kind: App") {
		t.Fatalf("drift only body: %+v", out)
	}

	rec = do(route, `{"repo":"a/b","path":"missing.txt","open_pr":true}`)
	if rec.Code != http.StatusCreated || len(prov.commits) != 1 || len(prov.prs) != 1 {
		t.Fatalf("export: %d commits=%d prs=%d %s", rec.Code, len(prov.commits), len(prov.prs), rec.Body.String())
	}
	got := prov.commits[0]
	if got.Changes[0].Path != "missing.txt" || strings.Contains(got.Changes[0].Content, "img:v1\n") == false {
		t.Fatalf("commit change: %+v", got.Changes[0])
	}
	if got.Message != "chore: export web to missing.txt" {
		t.Fatalf("message %q", got.Message)
	}
}
