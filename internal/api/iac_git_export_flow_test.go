package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

// A person exports an app and opens the pull request: the bot is the author,
// the branch sits under the prefix, and the audit trail has a commit and a PR row.
func TestAppIaCGitExportOpensPullRequestAsBot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	prov := &fakeWriteProvider{}
	rt.gitWriteback = fakeWriteConnector{p: prov}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/iac/export", `{"repo":"acme/infra","path":"missing.txt","open_pr":true,"pr_title":"Export web"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("export: %d %s", rec.Code, rec.Body.String())
	}
	if len(prov.commits) != 1 || len(prov.prs) != 1 {
		t.Fatalf("commits=%d prs=%d", len(prov.commits), len(prov.prs))
	}
	c, pr := prov.commits[0], prov.prs[0]
	if c.Author.Name != "levelrail-bot" || c.Author.Email != "levelrail-bot@users.noreply.github.com" {
		t.Errorf("author = %+v", c.Author)
	}
	if !strings.HasPrefix(c.Branch, "levelrail/") || c.Base != "main" {
		t.Errorf("branch %q base %q", c.Branch, c.Base)
	}
	if len(c.Changes) != 1 || c.Changes[0].Path != "missing.txt" || !strings.Contains(c.Changes[0].Content, "kind: App") {
		t.Errorf("changes = %+v", c.Changes)
	}
	if pr.Head != c.Branch || pr.Title != "Export web" || !strings.Contains(pr.Body, "Exported web to missing.txt") || !strings.Contains(pr.Body, "Compared with the previous file: missing.") {
		t.Errorf("pr = %+v", pr)
	}

	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, e := range entries {
		seen[e.Action] = e.Detail
	}
	// The PR number rides in the commit row, there is no separate PR row for an export.
	d, ok := seen["git.commit"]
	if !ok || !strings.Contains(d, "acme/infra") || !strings.Contains(d, c.Branch) || !strings.Contains(d, "missing.txt") || !strings.Contains(d, `"pr":7`) {
		t.Errorf("audit git.commit = %q (present %v)", d, ok)
	}
	if strings.Contains(seen["git.commit"], "kind: App") {
		t.Error("audit detail must not carry file content")
	}
}

// An agent set to hold gets a held answer and nothing reaches the provider.
func TestAppIaCGitExportHoldsAgentToken(t *testing.T) {
	// Admin mode needs the process wide AI control flag, so this test runs alone.
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db := newTestRouter(t)
	prov := &fakeWriteProvider{}
	rt.gitWriteback = fakeWriteConnector{p: prov}
	admin := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if err := db.UpdateAIControlSettings(context.Background(), "admin", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(context.Background(), "web", "env_dev"); err != nil {
		t.Fatal(err)
	}
	created := createTestAgent(t, rt, admin)
	if got := apiDo(t, rt, admin, "PUT", "/api/v1/agents/"+created.Agent.ID+"/budget", `{"max_deploys_per_day":1,"max_deletes_per_day":0,"on_exceed":"hold"}`); got.Code != http.StatusOK {
		t.Fatalf("set budget = %d %s", got.Code, got.Body.String())
	}

	got := gateDo(rt, http.MethodPost, "/api/v1/apps/web/iac/export", created.Token, `{"repo":"acme/infra","open_pr":true}`)
	var h heldActionResponse
	if got.Code != http.StatusAccepted || json.Unmarshal(got.Body.Bytes(), &h) != nil || !h.Held || h.ApprovalID == "" {
		t.Fatalf("agent export = %d %s, want 202 held", got.Code, got.Body.String())
	}
	if len(prov.commits) != 0 || len(prov.prs) != 0 {
		t.Fatalf("held export reached the provider: commits=%d prs=%d", len(prov.commits), len(prov.prs))
	}
	held := heldApprovals(t, db)
	if len(held) != 1 {
		t.Fatalf("held approvals = %d, want 1", len(held))
	}
	if want := "/api/v1/apps/web/iac/export?provider=github"; held[0].HeldPath != want {
		t.Fatalf("held path = %q, want %q", held[0].HeldPath, want)
	}
}
