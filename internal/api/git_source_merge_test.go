package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSetGitSource_KeepUnset(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	put := func(path, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, body))
		if rec.Code != want {
			t.Fatalf("status = %d, want %d, body = %s", rec.Code, want, rec.Body.String())
		}
	}
	const path = "/api/v1/apps/web/git-source"
	put(path+"?keep_unset=true", `{"repo_url":"https://github.com/org/web.git","base_directory":"apps/web","build_path":"apps/web/Dockerfile","databases":{"main":{"engine":"postgres"}}}`, http.StatusCreated)
	put(path+"?keep_unset=true", `{"branch":"release","trigger_mode":"release"}`, http.StatusOK)

	got, err := db.GetGitSource(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if got.BuildPath != "apps/web/Dockerfile" || got.BaseDirectory != "apps/web" || got.Branch != "release" || got.TriggerMode != "release" || len(got.Databases) != 1 {
		t.Fatalf("stored = %+v", got)
	}

	put(path+"?keep_unset=true", `{"build_type":"railpack","base_directory":""}`, http.StatusOK)
	if got, err = db.GetGitSource(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	if got.BuildPath != "" || got.BaseDirectory != "" || got.TriggerMode != "release" {
		t.Fatalf("stored after type change = %+v", got)
	}
	// A plain PUT still replaces the whole source.
	put(path, `{"repo_url":"https://github.com/org/web.git"}`, http.StatusOK)
	if got, err = db.GetGitSource(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	if got.Branch != "main" || got.TriggerMode != "push" || len(got.Databases) != 0 {
		t.Fatalf("stored after replace = %+v", got)
	}
}
