package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/store"
)

func TestCreatePATGitConnectionReattachesDisconnectedSources(t *testing.T) {
	srv := httptest.NewServer(fakeHost{wantAuth: "Bearer glpat-ok", scopes: `"api"`, repos: 1}.handler())
	defer srv.Close()
	rt, db := newGitConnTestRouter(t, newFakeGitConnSecrets())
	rt.gitlabAppClient = &gitlabapp.Client{HTTP: srv.Client()}
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()

	if err := db.SaveGitSourceWithAppAuth(ctx, store.GitSource{ServiceName: "web", RepoURL: srv.URL + "/jane/web.git", Branch: "main"}, true); err != nil {
		t.Fatalf("save git source: %v", err)
	}
	if err := db.SetGitSourceConnection(ctx, "web", "gone"); err != nil {
		t.Fatalf("set git source connection: %v", err)
	}

	rec := gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/git-connections", `{"provider":"gitlab","instance_url":"`+srv.URL+`","token":"glpat-ok"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	gs, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatalf("get git source: %v", err)
	}
	if want := decodeConn(t, rec).ID; gs.ConnectionID != want {
		t.Errorf("connection = %q, want %q", gs.ConnectionID, want)
	}
}
