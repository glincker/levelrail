package gitwriteback

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// forgeServer answers from a table keyed by "METHOD escaped-path" and records POST bodies.
func forgeServer(t *testing.T, routes map[string]string, posts map[string]map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.EscapedPath()
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			body := map[string]any{}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("decode %s: %v", key, err)
			}
			posts[key] = body
		}
		reply, ok := routes[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if reply == "403" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func forgeCommit() CommitRequest {
	return CommitRequest{
		Repo: Repo{Owner: "grp/sub", Name: "app"}, Branch: "levelrail/x", Message: "m",
		Changes: []Change{{Path: "a.txt", Content: "new"}, {Path: "new.txt", Content: "hi"}},
		Author:  Identity{Name: "bot", Email: "bot@example.test"},
	}
}

func TestGitLabCommitNewBranch(t *testing.T) {
	const project = "/projects/grp%2Fsub%2Fapp"
	posts := map[string]map[string]any{}
	srv := forgeServer(t, map[string]string{
		"GET " + project: `{"default_branch":"main"}`,
		"GET " + project + "/repository/branches/main": `{"commit":{"id":"base1"}}`,
		"GET " + project + "/repository/files/a.txt":   `{"content":"b2xk","blob_id":"b1"}`,
		"POST " + project + "/repository/commits":      `{"id":"c1","web_url":"u"}`,
	}, posts)
	g := &GitLab{HTTP: srv.Client(), API: srv.URL}

	res, err := g.Commit(context.Background(), "tok", forgeCommit())
	if err != nil || res.CommitSHA != "c1" || res.Base != "main" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	body := posts["POST "+project+"/repository/commits"]
	raw, _ := json.Marshal(body["actions"])
	if body["start_sha"] != "base1" || !strings.Contains(string(raw), `"action":"update"`) || !strings.Contains(string(raw), `"action":"create"`) {
		t.Fatalf("body: %v", body)
	}
}

func TestGiteaCommitExistingBranch(t *testing.T) {
	const repo = "/repos/grp/app"
	posts := map[string]map[string]any{}
	srv := forgeServer(t, map[string]string{
		"GET " + repo:                           `{"default_branch":"main"}`,
		"GET " + repo + "/branches/levelrail/x": `{}`,
		"GET " + repo + "/contents/a.txt":       `{"type":"file","sha":"s1","content":"b2xk"}`,
		"POST " + repo + "/contents":            `{"commit":{"sha":"c2"}}`,
	}, posts)
	g := &Gitea{HTTP: srv.Client(), API: srv.URL}
	req := forgeCommit()
	req.Repo.Owner = "grp"

	res, err := g.Commit(context.Background(), "tok", req)
	if err != nil || res.CommitSHA != "c2" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	body := posts["POST "+repo+"/contents"]
	if body["branch"] != "levelrail/x" || body["new_branch"] != nil {
		t.Fatalf("body: %v", body)
	}

	req.BaseSHA = "abc"
	if _, err := g.Commit(context.Background(), "tok", req); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("pinned sha: %v", err)
	}
}

func TestForgeForbiddenNeedsWriteAccess(t *testing.T) {
	srv := forgeServer(t, map[string]string{"GET /repos/a/b": "403"}, map[string]map[string]any{})
	g := &Gitea{HTTP: srv.Client(), API: srv.URL}
	if _, err := g.DefaultBranch(context.Background(), "tok", Repo{Owner: "a", Name: "b"}); !errors.Is(err, ErrNeedsWriteApp) {
		t.Fatalf("err: %v", err)
	}
}
