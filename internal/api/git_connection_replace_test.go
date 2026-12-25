package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// replaceFixture is a stored token connection of account ann with one app source, marked rejected by the host.
func replaceFixture(t *testing.T) (*Router, *store.DB, *fakeGitConnSecrets, *credFakeGitLab, store.GitConnection, func(body string) *httptest.ResponseRecorder) {
	t.Helper()
	fake := &credFakeGitLab{
		fakeGitLabAppClient: &fakeGitLabAppClient{accountByToken: map[string]gitlabapp.Account{
			"glpat-old": {ID: "1", Login: "ann"}, "glpat-new": {ID: "1", Login: "ann"}, "glpat-bob": {ID: "2", Login: "bob"},
		}},
		info: gitlabapp.TokenInfo{Scopes: []string{"api"}, ExpiresAt: "2026-12-31"},
	}
	rt, db, secrets, _ := newCredRouter(t, nil, fake)
	cookie := loginTestSession(t, rt, db)
	post := func(body string) *httptest.ResponseRecorder {
		return gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/git-connections", body)
	}
	rec := post(`{"provider":"gitlab","instance_url":"https://gitlab.example.com","token":"glpat-old"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed status = %d body = %s", rec.Code, rec.Body.String())
	}
	c, err := db.GetGitConnection(t.Context(), decodeConn(t, rec).ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "web", RepoURL: "https://gitlab.example.com/g/p.git", Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourceConnection(t.Context(), "web", c.ID); err != nil {
		t.Fatal(err)
	}
	rt.recordGitConn(t.Context(), &gitConnError{Provider: c.Provider, Key: c.ID, Status: store.GitConnNeedsReauthorize, Detail: "rejected"})
	return rt, db, secrets, fake, c, post
}

func TestReplaceGitTokenKeepsConnectionAndSources(t *testing.T) {
	rt, _, secrets, fake, c, post := replaceFixture(t)
	gitPendingTokens.Store(gitPendingKey{rt: rt, id: c.ID}, gitPendingToken{token: "stale"})
	fake.info.ExpiresAt = "2027-06-30"

	rec := post(`{"replace_connection_id":"` + c.ID + `","token":" glpat-new\n"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "glpat-") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var out gitReplaceResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != c.ID || len(out.Sources) != 1 || out.Sources[0] != "web" || !strings.HasPrefix(out.ExpiresAt, "2027-06-30") || out.Connection.Status != store.GitConnOK {
		t.Fatalf("response = %+v", out)
	}
	if v, _ := secrets.Resolve(t.Context(), c.SecretsKey, gitConnAccessTokenKey); v != "glpat-new" {
		t.Fatal("the new token was not stored on the connection")
	}
	if _, pending := gitPendingTokens.Load(gitPendingKey{rt: rt, id: c.ID}); pending {
		t.Fatal("a token kept from a failed rotation must not overwrite the new one")
	}
}

func TestReplaceGitTokenRefusalsKeepOldToken(t *testing.T) {
	tests := []struct {
		name, id, extra, token string
		prep                   func(f *credFakeGitLab)
		status                 int
		want                   string
	}{
		{name: "other account", token: "glpat-bob", status: http.StatusConflict, want: "belongs to bob"},
		{name: "other host", token: "glpat-new", extra: `"instance_url":"https://git.other.example",`, status: http.StatusConflict, want: "gitlab.example.com"},
		{name: "other provider", token: "glpat-new", extra: `"provider":"gitea",`, status: http.StatusConflict, want: "not gitea"},
		{name: "missing scope", token: "glpat-new", prep: func(f *credFakeGitLab) { f.info.Scopes = []string{"read_api"} }, status: http.StatusBadRequest, want: "missing the scopes: api"},
		{name: "rejected by host", token: "glpat-new", prep: func(f *credFakeGitLab) { f.accountErr = &gitprovider.APIError{StatusCode: http.StatusUnauthorized} }, status: http.StatusBadGateway, want: "did not accept"},
		{name: "more than a token", token: "two words", status: http.StatusBadRequest, want: "single value"},
		{name: "empty", token: "", status: http.StatusBadRequest, want: "required"},
		{name: "unknown connection", id: "gc_missing", token: "glpat-new", status: http.StatusNotFound, want: "no such"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, _, secrets, fake, c, post := replaceFixture(t)
			if tt.prep != nil {
				tt.prep(fake)
			}
			id := tt.id
			if id == "" {
				id = c.ID
			}
			rec := post(`{` + tt.extra + `"replace_connection_id":"` + id + `","token":"` + tt.token + `"}`)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) || strings.Contains(rec.Body.String(), "glpat-") {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
			if v, _ := secrets.Resolve(t.Context(), c.SecretsKey, gitConnAccessTokenKey); v != "glpat-old" {
				t.Fatal("a refusal must leave the old token in place")
			}
			if got := rt.gitConnHealth(t.Context(), c.ID); got.Status != store.GitConnNeedsReauthorize {
				t.Fatalf("health = %+v, a refusal must not clear it", got)
			}
		})
	}
}

func TestReplaceGitTokenRefusesOAuthConnection(t *testing.T) {
	_, db, secrets, _, _, post := replaceFixture(t)
	c := seedGitConn(t, db, secrets, gitProviderGitLab, "gitlab.example.com", "1", true)
	rec := post(`{"replace_connection_id":"` + c.ID + `","token":"glpat-new"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Re-authorize") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if v, _ := secrets.Resolve(t.Context(), c.SecretsKey, gitConnAccessTokenKey); v != "at-1" {
		t.Fatal("the authorized token was changed")
	}
}

func TestReplaceGitTokenSaveFailureKeepsOldToken(t *testing.T) {
	_, _, secrets, _, c, post := replaceFixture(t)
	secrets.setErr = errFakeSecretNotSet
	rec := post(`{"replace_connection_id":"` + c.ID + `","token":"glpat-new"}`)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "glpat-") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if v, _ := secrets.Resolve(t.Context(), c.SecretsKey, gitConnAccessTokenKey); v != "glpat-old" {
		t.Fatal("a failed save must leave the old token in place")
	}
}
