package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type ciBatchGitSources struct {
	GitSourceStore
	gets, lists int
}

func (c *ciBatchGitSources) GetGitSource(ctx context.Context, name string) (*store.GitSource, error) {
	c.gets++
	return c.GitSourceStore.GetGitSource(ctx, name)
}

func (c *ciBatchGitSources) ListGitSources(ctx context.Context) ([]store.GitSourceSummary, error) {
	c.lists++
	return c.GitSourceStore.ListGitSources(ctx)
}

func TestListCIReposReadsGitSourcesOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, name := range []string{"a", "b", "c"} {
		if err := db.CreateBuildOnlyService(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a", "b"} {
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: name, RepoURL: "https://github.com/acme/" + name + ".git", Branch: "main"}); err != nil {
			t.Fatal(err)
		}
	}
	src := &ciBatchGitSources{GitSourceStore: rt.gitSources}
	rt.gitSources = src

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/ci/repos", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got []ciRepoResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Branch != "main" || got[1].RepoURL != repoIdentity("https://github.com/acme/b.git") || got[2].RepoURL != "" {
		t.Fatalf("repos = %+v", got)
	}
	if src.gets != 0 || src.lists != 1 {
		t.Fatalf("gets = %d, lists = %d, want 0 and 1", src.gets, src.lists)
	}
}
