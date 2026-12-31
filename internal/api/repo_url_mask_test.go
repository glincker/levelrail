package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// credentialURL builds a fake credentialed URL from parts so no literal looks like a secret.
func credentialURL(user, rest string) string {
	return "https://" + url.UserPassword(user, "hunter2").String() + "@" + rest
}

func TestMaskRepoURL(t *testing.T) {
	for in, want := range map[string]string{
		credentialURL("user", "git.example.com/o/r.git"):                         "https://redacted@git.example.com/o/r.git",
		"https://" + url.User("faketoken").String() + "@git.example.com/o/r.git": "https://redacted@git.example.com/o/r.git",
		"https://git.example.com/o/r.git":                                        "https://git.example.com/o/r.git",
		"ssh://git@git.example.com/o/r.git":                                      "ssh://git@git.example.com/o/r.git",
		"git@git.example.com:o/r.git":                                            "git@git.example.com:o/r.git",
	} {
		if got := maskRepoURL(in); got != want {
			t.Errorf("maskRepoURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGitSourceRepoURLCredentialIsMaskedAndKept(t *testing.T) {
	stored := credentialURL("user", "git.example.com/o/r.git")
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	seedApp(t, db, "web")
	cookie := loginTestSession(t, rt, db)
	put := func(repoURL string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/git-source",
			`{"repo_url":"`+repoURL+`"}`))
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("put status = %d, body = %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	if body := put(stored); strings.Contains(body, "hunter2") {
		t.Fatalf("put response leaks the password: %s", body)
	}
	for _, path := range []string{"/api/v1/apps/web/git-source", "/api/v1/apps/git-sources"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hunter2") {
			t.Fatalf("GET %s: status = %d, body = %s", path, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/git-source", ""))
	var got gitSourceResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	put(got.RepoURL)
	gs, err := db.GetGitSource(context.Background(), "web")
	if err != nil {
		t.Fatalf("load git source: %v", err)
	}
	if gs.RepoURL != stored {
		t.Fatal("saving the masked URL back replaced the stored credential")
	}

	other := "https://git.example.com/o/other.git"
	put(other)
	if gs, err = db.GetGitSource(context.Background(), "web"); err != nil || gs.RepoURL != other {
		t.Fatalf("a different URL must be saved as sent, err = %v", err)
	}
}
