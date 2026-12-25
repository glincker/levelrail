package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/langeol"
	"github.com/glincker/levelrail/internal/store"
)

// languageForge serves the committed files at the branch head and remembers open pull requests.
type languageForge struct {
	*repoFixProvider
	failPR bool
	// What happened to the branch or pull request after it was made.
	edited     string
	extra      []string
	retargeted string
}

func (f *languageForge) GetFile(ctx context.Context, tok string, repo gitwriteback.Repo, ref, p string) (gitwriteback.File, error) {
	if ref == "abc123" {
		for _, c := range f.commits[len(f.commits)-1].Changes {
			if c.Path == p {
				return gitwriteback.File{Path: p, Content: cmp.Or(f.edited, c.Content)}, nil
			}
		}
		return gitwriteback.File{}, gitwriteback.ErrNotFound
	}
	return f.repoFixProvider.GetFile(ctx, tok, repo, ref, p)
}

func (f *languageForge) OpenPullRequest(ctx context.Context, tok string, req gitwriteback.PullRequestRequest) (gitwriteback.PullRequest, error) {
	if f.failPR {
		f.failPR = false
		return gitwriteback.PullRequest{}, errors.New("provider down")
	}
	return f.repoFixProvider.OpenPullRequest(ctx, tok, req)
}

func (f *languageForge) FindOpenPullRequest(_ context.Context, _ string, _ gitwriteback.Repo, head, _ string) (gitwriteback.PullRequest, bool, error) {
	for _, pr := range f.prs {
		if pr.Head == head {
			return gitwriteback.PullRequest{Number: 7, Head: head, Base: cmp.Or(f.retargeted, pr.Base)}, true, nil
		}
	}
	return gitwriteback.PullRequest{}, false, nil
}

func (f *languageForge) ChangedFiles(context.Context, string, gitwriteback.Repo, string, string) ([]string, error) {
	names := f.extra
	for _, c := range f.commits[len(f.commits)-1].Changes {
		names = append(names, c.Path)
	}
	return names, nil
}

type languageConnector struct{ p *languageForge }

func (c languageConnector) connect(context.Context, string, string, bool) (gitwriteback.Provider, string, error) {
	return c.p, "not-the-apps-token", nil
}

func TestLanguageVersionPullRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	prov := &repoFixProvider{files: map[string]string{".nvmrc": "v16\n"}, tokens: map[string]bool{}}
	forge := &languageForge{repoFixProvider: prov, failPR: true}
	rt.gitWriteback = languageConnector{p: forge}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "railpack"}); err != nil {
		t.Fatal(err)
	}
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, "app-own-token"); err != nil {
		t.Fatal(err)
	}

	preview := func() languageVersionResource {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/language-version", ""))
		var out languageVersionResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	open := func(to, digest string) (int, string) {
		body := `{"product":"node","to":"` + to + `","digest":"` + digest + `"}`
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/language-version/pull-request", body))
		return rec.Code, rec.Body.String()
	}

	got := preview()
	if got.Status != langeol.StatusExpired || got.Change == nil || got.Change.To != "22" || got.Change.Digest == "" || len(prov.commits) != 0 {
		t.Fatalf("detection: %+v %+v", got, got.Change)
	}
	reviewed := got.Change.Digest
	prov.files[".nvmrc"] = "v16.1\n"
	if code, body := open("22", reviewed); code != http.StatusConflict || len(prov.commits) != 0 {
		t.Fatalf("file changed after review: %d %s", code, body)
	}
	if code, body := open("18", preview().Change.Digest); code != http.StatusBadRequest || len(prov.commits) != 0 {
		t.Fatalf("expired target: %d %s", code, body)
	}
	reviewed = preview().Change.Digest
	if code, body := open("22", reviewed); code == http.StatusCreated || len(prov.commits) != 1 {
		t.Fatalf("pull request failure: %d %s", code, body)
	}
	// The branch is there with no pull request: the retry opens one, writing nothing.
	if code, body := open("22", reviewed); code != http.StatusCreated || len(prov.commits) != 1 || len(prov.prs) != 1 {
		t.Fatalf("retry: %d %s", code, body)
	}
	if c := prov.commits[0]; c.Changes[0].Content != "v22\n" || c.Base != "main" || !strings.HasPrefix(c.Branch, "levelrail/runtime-node-22-") {
		t.Fatalf("commit %+v", c)
	}
	if code, body := open("22", reviewed); code != http.StatusOK || !strings.Contains(body, `"already_open":true`) || len(prov.commits) != 1 {
		t.Fatalf("second open: %d %s", code, body)
	}
	forge.edited = "v23\n"
	if code, body := open("22", reviewed); code != http.StatusConflict {
		t.Fatalf("edited branch: %d %s", code, body)
	}
	forge.edited, forge.extra = "", []string{"deploy.sh"}
	if code, body := open("22", reviewed); code != http.StatusConflict {
		t.Fatalf("extra file: %d %s", code, body)
	}
	forge.extra, forge.retargeted = nil, "other"
	if code, body := open("22", reviewed); code != http.StatusCreated || len(prov.prs) != 2 {
		t.Fatalf("retargeted: %d %s", code, body)
	}

	// Without a connection the lookup is counted once, then answered from cache.
	seedApp(t, db, "bare")
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "bare", RepoURL: "https://github.com/acme/bare.git", Branch: "main", BuildType: "railpack"}); err != nil {
		t.Fatal(err)
	}
	used := rt.languageVersions.reads.used
	for range 2 {
		serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/bare/language-version", ""))
	}
	if rt.languageVersions.reads.used != used+1 {
		t.Fatalf("reads %d, was %d", rt.languageVersions.reads.used, used)
	}
}

func TestLanguageVersionFleet(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	list := func() languageFleetResource {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/updates/language-versions", ""))
		var out languageFleetResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Items == nil {
			t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	if got := list(); len(got.Items) != 0 {
		t.Fatalf("empty store: %+v", got)
	}
	seedApp(t, db, "mystery")
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "old", Image: "node:16-alpine", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "base", Image: "alpine:3.25", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	got := list()
	// A supported base system alone never counts as fine.
	if got.Unknown != 2 || got.MaxPick == 0 {
		t.Fatalf("base only: %+v", got)
	}
	if got.Expired != 1 || got.Items[0].App != "old" || got.Items[1].Status != langeol.StatusUnknown {
		t.Fatalf("fleet: %+v", got)
	}
}
