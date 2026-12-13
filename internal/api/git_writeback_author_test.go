package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A per repository override wins for that repository only, in both the
// author preview and the commit that follows.
func TestGitWritebackAuthorOverride(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	prov := &fakeWriteProvider{}
	rt.gitWriteback = fakeWriteConnector{p: prov}
	cookie := loginTestSession(t, rt, db)
	do := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		return rec
	}

	put := `{"value":["acme/web=Web Bot <web@acme.test>"]}`
	if rec := do(http.MethodPut, "/api/v1/settings/runtime/git.author_overrides", put); rec.Code != http.StatusOK {
		t.Fatalf("set overrides: %d %s", rec.Code, rec.Body.String())
	}

	author := func(repo string) string {
		rec := do(http.MethodGet, "/api/v1/git/repos/"+repo+"/author", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("author %s: %d %s", repo, rec.Code, rec.Body.String())
		}
		var out struct {
			Author struct{ Name, Email string } `json:"author"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Author.Name + " <" + out.Author.Email + ">"
	}
	if got := author("acme/web"); got != "Web Bot <web@acme.test>" {
		t.Errorf("override repo author = %q", got)
	}
	if got := author("acme/api"); got != "levelrail-bot <levelrail-bot@users.noreply.github.com>" {
		t.Errorf("other repo author = %q", got)
	}

	body := `{"message":"docs: add a","changes":[{"path":"docs/a.md","content":"hi"}]}`
	if rec := do(http.MethodPost, "/api/v1/git/repos/acme/web/commits", body); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body.String())
	}
	if len(prov.commits) != 1 || prov.commits[0].Author.Name != "Web Bot" || prov.commits[0].Author.Email != "web@acme.test" {
		t.Fatalf("commit author = %+v", prov.commits)
	}
}
