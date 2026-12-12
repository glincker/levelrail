package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/store"
)

type fakeWriteProvider struct {
	commits []gitwriteback.CommitRequest
	prs     []gitwriteback.PullRequestRequest
}

func (f *fakeWriteProvider) DefaultBranch(context.Context, string, gitwriteback.Repo) (string, error) {
	return "main", nil
}

func (f *fakeWriteProvider) GetFile(_ context.Context, _ string, _ gitwriteback.Repo, ref, p string) (gitwriteback.File, error) {
	if p == "missing.txt" {
		return gitwriteback.File{}, gitwriteback.ErrNotFound
	}
	return gitwriteback.File{Path: p, Ref: ref, Content: "hello"}, nil
}

func (f *fakeWriteProvider) ListDir(context.Context, string, gitwriteback.Repo, string, string) ([]gitwriteback.Entry, error) {
	return []gitwriteback.Entry{{Path: "README.md", Type: "file"}}, nil
}

func (f *fakeWriteProvider) Commit(_ context.Context, _ string, req gitwriteback.CommitRequest) (gitwriteback.CommitResult, error) {
	f.commits = append(f.commits, req)
	return gitwriteback.CommitResult{Branch: req.Branch, Base: req.Base, CommitSHA: "abc123"}, nil
}

func (f *fakeWriteProvider) HeadCommit(context.Context, string, gitwriteback.Repo, string) (string, error) {
	return "headsha1", nil
}

func (f *fakeWriteProvider) OpenPullRequest(_ context.Context, _ string, req gitwriteback.PullRequestRequest) (gitwriteback.PullRequest, error) {
	f.prs = append(f.prs, req)
	return gitwriteback.PullRequest{Number: 7, URL: "https://x/pull/7", Head: req.Head, Base: req.Base}, nil
}

type fakeWriteConnector struct{ p *fakeWriteProvider }

func (c fakeWriteConnector) connect(context.Context, string, string, bool) (gitwriteback.Provider, string, error) {
	return c.p, "tok", nil
}

func TestGitWriteback(t *testing.T) {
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

	if rec := do(http.MethodGet, "/api/v1/git/repos/a/b/file?path=README.md", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "hello") {
		t.Fatalf("file get: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/git/repos/a/b/file?path=missing.txt", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing file: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/git/repos/a/b/tree", ""); rec.Code != http.StatusOK {
		t.Fatalf("tree: %d", rec.Code)
	}

	ok := `{"message":"docs: add a","open_pr":true,"changes":[{"path":"docs/a.md","content":"hi"}]}`
	rec := do(http.MethodPost, "/api/v1/git/repos/a/b/commits", ok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body.String())
	}
	var resp gitCommitResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.CommitSHA != "abc123" || resp.PullRequest == nil || resp.PullRequest.Number != 7 {
		t.Fatalf("response: %+v", resp)
	}
	if got := prov.commits[0]; got.Author.Name != "levelrail-bot" || !strings.HasPrefix(got.Branch, "levelrail/") || got.Base != "main" {
		t.Fatalf("commit request: %+v", got)
	}

	secret := `{"message":"m","changes":[{"path":"k.txt","content":"aws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\nid AKIAIOSFODNN7EXAMPLE"}]}` //nolint:gosec // fake credential for the scanner
	n := len(prov.commits)
	if rec := do(http.MethodPost, "/api/v1/git/repos/a/b/commits", secret); rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "wJalrXUtn") {
		t.Fatalf("secret commit: %d %s", rec.Code, rec.Body.String())
	}
	if len(prov.commits) != n {
		t.Fatal("refused commit reached the provider")
	}
	if rec := do(http.MethodPost, "/api/v1/git/repos/a/b/commits", `{"branch":"main","message":"m","changes":[{"path":"a","content":"x"}]}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("default branch commit: %d", rec.Code)
	}

	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Action] = true
	}
	if !seen["git.commit"] || !seen["git.commit.refused"] {
		t.Errorf("audit actions seen: %v", seen)
	}
}
