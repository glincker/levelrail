package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	healthToken = "health-test-token"
	healthSHA   = "1111111111111111111111111111111111111111"
)

func newGitHealthRouter(t *testing.T, apps map[string]string) (*Router, *store.DB, *http.Cookie, *fakeGitSourceSecrets) {
	t.Helper()
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	for name, url := range apps {
		seedApp(t, db, name)
		if err := db.SaveGitSource(context.Background(), store.GitSource{ServiceName: name, RepoURL: url, Branch: "master", BuildType: "dockerfile"}); err != nil {
			t.Fatal(err)
		}
	}
	rt.lookupRepo = func(context.Context, gitprovider.RepoTarget) (gitprovider.RepoInfo, error) {
		return gitprovider.RepoInfo{}, transport.ErrRepositoryNotFound
	}
	rt.commitExists = func(context.Context, gitprovider.RepoTarget, string) (bool, error) { return false, nil }
	return rt, db, cookie, secrets
}

func TestGitSourceHealth_Causes(t *testing.T) {
	rt, _, cookie, _ := newGitHealthRouter(t, map[string]string{
		"gone":    "https://github.com/acme/gone",
		"locked":  "https://github.com/acme/locked",
		"branch":  "https://github.com/acme/branch",
		"renamed": "https://github.com/acme/shop",
		"fine":    "https://github.com/acme/fine",
	})
	rt.listRemoteRefs = func(_ context.Context, url, _ string) (gitRemoteRefs, error) {
		switch {
		case strings.HasSuffix(url, "/gone"):
			return gitRemoteRefs{}, transport.ErrRepositoryNotFound
		case strings.HasSuffix(url, "/locked"):
			return gitRemoteRefs{}, transport.ErrAuthorizationFailed
		case strings.HasSuffix(url, "/branch"):
			return gitRemoteRefs{Branches: map[string]string{"main": healthSHA}, Default: "main"}, nil
		}
		return gitRemoteRefs{Branches: map[string]string{"master": healthSHA}}, nil
	}
	rt.lookupRepo = func(_ context.Context, target gitprovider.RepoTarget) (gitprovider.RepoInfo, error) {
		if target.Path == "acme/shop" {
			return gitprovider.RepoInfo{Path: "acme-labs/shop"}, nil
		}
		return gitprovider.RepoInfo{Path: target.Path}, nil
	}

	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/git-sources/health", ""))
	var out gitHealthResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("health = %d %s", rec.Code, rec.Body)
	}
	got := map[string]gitHealthGroup{}
	for _, g := range out.Groups {
		got[g.Apps[0].Name] = g
	}
	want := map[string]string{"gone": gitCauseRepoNotFound, "locked": gitCauseLoginRefused, "branch": gitCauseBranchMissing, "renamed": gitCauseMoved}
	if len(got) != len(want) {
		t.Fatalf("groups = %+v", out.Groups)
	}
	for app, cause := range want {
		if got[app].Cause != cause {
			t.Errorf("%s cause = %q, want %q", app, got[app].Cause, cause)
		}
	}
	if got["branch"].SuggestedBranch != "main" || got["renamed"].SuggestedURL != "https://github.com/acme-labs/shop" {
		t.Errorf("suggestions = %+v / %+v", got["branch"], got["renamed"])
	}
}

func TestGitSourceAttention_StoredCauseOnly(t *testing.T) {
	rt, db, cookie, _ := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/shop"})
	rt.listRemoteRefs = func(context.Context, string, string) (gitRemoteRefs, error) {
		t.Fatal("the attention feed must not look anything up")
		return gitRemoteRefs{}, nil
	}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")
	if items := rt.gitSourceAttentionItems(req, []string{AbilityRoot, AbilityRead}); len(items) != 0 {
		t.Fatalf("healthy source raised %+v", items)
	}
	if err := db.SetGitSourcePollResult(context.Background(), "web", time.Now(), "["+gitCauseBranchMissing+"] gone"); err != nil {
		t.Fatal(err)
	}
	items := rt.gitSourceAttentionItems(req, []string{AbilityRoot, AbilityRead})
	if len(items) != 1 || items[0].Subject != "github.com/acme/shop" || items[0].Params["cause"] != gitCauseBranchMissing {
		t.Fatalf("items = %+v", items)
	}
	tenant := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, &teamScope{roles: map[string]string{"t1": "admin"}}))
	if items := rt.gitSourceAttentionItems(tenant, []string{AbilityRead}); len(items) != 0 {
		t.Fatalf("a member of another team got %+v, whose page is closed to them", items)
	}
}

func repoint(t *testing.T, rt *Router, cookie *http.Cookie, body repointRequest) (int, repointResponse) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/git-sources/repoint", string(raw)))
	var out repointResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestRepoint_ConfirmsUnprovenAndNeverDeploys(t *testing.T) {
	const from, to = "https://github.com/acme/shop", "https://github.com/acme-labs/shop"
	rt, db, cookie, secrets := newGitHealthRouter(t, map[string]string{"api": from, "web": from})
	ctx := context.Background()
	for _, app := range []string{"api", "web"} {
		_ = secrets.SetValue(ctx, store.GitSourceSecretsKey(app), gitSourceTokenKey, healthToken)
		_ = secrets.SetValue(ctx, store.GitSourceSecretsKey(app), gitSourceSecretKey, "hook")
	}
	sha := map[string]string{"api": healthSHA, "web": strings.Repeat("2", 40)}
	for app, c := range sha {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d-" + app, ServiceName: app, Image: "img", CommitSHA: c,
			Source: store.DeployAttemptSourcePoll, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	rt.listRemoteRefs = func(context.Context, string, string) (gitRemoteRefs, error) {
		return gitRemoteRefs{Branches: map[string]string{"master": healthSHA}}, nil
	}

	req := repointRequest{From: from, To: to, DryRun: true}
	code, plan := repoint(t, rt, cookie, req)
	if code != http.StatusOK || len(plan.Rows) != 2 || plan.Rows[0].NeedsConfirm || !plan.Rows[1].NeedsConfirm {
		t.Fatalf("plan = %d %+v", code, plan)
	}
	if gs, _ := db.GetGitSource(ctx, "api"); gs.RepoURL != from {
		t.Fatalf("dry run wrote %s", gs.RepoURL)
	}
	req.DryRun = false
	if code, _ := repoint(t, rt, cookie, req); code != http.StatusConflict {
		t.Fatalf("apply without the plan hash = %d, want 409", code)
	}
	req.PlanHash = plan.PlanHash
	code, res := repoint(t, rt, cookie, req)
	if code != http.StatusOK || res.Rows[0].Status != repointDone || res.Rows[1].Status != repointSkipped {
		t.Fatalf("apply = %d %+v", code, res)
	}
	moved, _ := db.GetGitSource(ctx, "api")
	kept, _ := db.GetGitSource(ctx, "web")
	rel, _ := db.GetGitSourceReliability(ctx, "api")
	if moved.RepoURL != to || kept.RepoURL != from || rel.LastSeenHead != healthSHA {
		t.Fatalf("moved=%s kept=%s head=%s", moved.RepoURL, kept.RepoURL, rel.LastSeenHead)
	}
	if got, _ := secrets.Resolve(ctx, store.GitSourceSecretsKey("api"), gitSourceTokenKey); got != healthToken {
		t.Fatal("same host repoint dropped the deploy token")
	}
	if attempts, _ := db.ListDeployAttempts(ctx, "api"); len(attempts) != 1 {
		t.Fatalf("repoint deployed: %d attempts", len(attempts))
	}
}

func TestRepoint_NeverSendsTokenToAnotherHost(t *testing.T) {
	const from, to = "https://github.com/acme/shop", "https://git.example.com/acme/shop"
	rt, _, cookie, secrets := newGitHealthRouter(t, map[string]string{"web": from})
	_ = secrets.SetValue(context.Background(), store.GitSourceSecretsKey("web"), gitSourceTokenKey, healthToken)
	rt.listRemoteRefs = func(_ context.Context, _, token string) (gitRemoteRefs, error) {
		if token != "" {
			t.Fatal("a stored token was sent to another host")
		}
		return gitRemoteRefs{}, transport.ErrAuthenticationRequired
	}
	code, plan := repoint(t, rt, cookie, repointRequest{From: from, To: to, DryRun: true})
	if code != http.StatusOK || len(plan.Rows) != 1 || plan.Rows[0].Blocked != repointNeedsConnection {
		t.Fatalf("plan = %d %+v", code, plan)
	}
}

// moveApps reads the plan and applies it, confirming every app.
func moveApps(t *testing.T, rt *Router, cookie *http.Cookie, req repointRequest) repointResponse {
	t.Helper()
	req.DryRun = true
	code, plan := repoint(t, rt, cookie, req)
	if code != http.StatusOK {
		t.Fatalf("plan = %d", code)
	}
	req.DryRun, req.PlanHash = false, plan.PlanHash
	for _, r := range plan.Rows {
		req.ConfirmUnproven = append(req.ConfirmUnproven, r.App)
	}
	code, res := repoint(t, rt, cookie, req)
	if code != http.StatusOK {
		t.Fatalf("apply = %d", code)
	}
	return res
}

func masterRefs(context.Context, string, string) (gitRemoteRefs, error) {
	return gitRemoteRefs{Branches: map[string]string{"master": healthSHA}}, nil
}

// limitedToken stores a token that holds abilities but is denied action on one app.
func limitedToken(t *testing.T, db *store.DB, abilities []string, action, app string) string {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "lim", Name: "lim", TokenHash: hashToken("tok-lim"), Abilities: abilities}); err != nil {
		t.Fatal(err)
	}
	doc := `{"Statement":[{"Effect":"Deny","Action":["` + action + `"],"Resource":["app:` + app + `"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_lim", Name: "lim", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_lim", "pol_lim", store.PrincipalTypeToken, "lim"); err != nil {
		t.Fatal(err)
	}
	return "tok-lim"
}

func TestRepoint_NeverGrantsBindMountApproval(t *testing.T) {
	const from, to = "https://github.com/acme/shop", "https://github.com/acme-labs/shop"
	for _, approved := range []bool{false, true} {
		rt, db, cookie, _ := newGitHealthRouter(t, map[string]string{"web": from})
		rt.listRemoteRefs = masterRefs
		if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "web", RepoURL: from, Branch: "master", BuildType: "dockerfile", BindMountsApproved: approved,
			Services: map[string]spec.Service{"web": {Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}}}}}); err != nil {
			t.Fatal(err)
		}
		if res := moveApps(t, rt, cookie, repointRequest{From: from, To: to}); res.Rows[0].Status != repointDone {
			t.Fatalf("rows = %+v", res.Rows)
		}
		if gs, _ := db.GetGitSource(t.Context(), "web"); gs.RepoURL != to || gs.BindMountsApproved != approved {
			t.Fatalf("approved %v became %v at %s", approved, gs.BindMountsApproved, gs.RepoURL)
		}
	}
}

func TestGitFlavorFor_ExactInstanceOnly(t *testing.T) {
	rt, db, _, _ := newGitHealthRouter(t, nil)
	if err := db.SaveGitHubAppConnection(t.Context(), store.GitHubAppConnection{AppID: 1, ClientID: "c", InstanceURL: "https://ghe.example.com:8443", CreatedAt: "2026-10-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{
		"https://ghe.example.com:8443/acme/shop": "https://ghe.example.com:8443/api/v3",
		"https://ghe.example.com/acme/shop":      "",
		"http://ghe.example.com:8443/acme/shop":  "",
		"https://github.com/acme/shop":           "https://api.github.com",
		"https://github.com:443/acme/shop":       "https://api.github.com",
		"https://github.com:8443/acme/shop":      "",
		"https://gitlab.com:8443/acme/shop":      "",
		"https://codeberg.org:8443/acme/shop":    "",
	} {
		if _, base := rt.gitFlavorFor(t.Context(), url, ""); base != want {
			t.Errorf("api base of %s = %q, want %q", url, base, want)
		}
	}
}

func TestRepoint_SkipsAppChangedAfterThePlan(t *testing.T) {
	const from, to = "https://github.com/acme/shop", "https://git.example.com/acme/shop"
	rt, db, cookie, secrets := newGitHealthRouter(t, map[string]string{"web": from})
	key := store.GitSourceSecretsKey("web")
	_ = secrets.SetValue(t.Context(), key, gitSourceTokenKey, healthToken)
	calls := 0
	rt.listRemoteRefs = func(ctx context.Context, url, token string) (gitRemoteRefs, error) {
		// The second listing belongs to the apply, after the source was loaded.
		if calls++; calls == 2 {
			if err := db.SetGitSourceBuild(ctx, "web", "dockerfile", "Dockerfile.new", "", "", ""); err != nil {
				t.Error(err)
			}
		}
		return masterRefs(ctx, url, token)
	}
	res := moveApps(t, rt, cookie, repointRequest{From: from, To: to})
	if res.Rows[0].Status != repointSkipped || res.Rows[0].Blocked != repointChanged {
		t.Fatalf("rows = %+v", res.Rows)
	}
	if gs, _ := db.GetGitSource(t.Context(), "web"); gs.RepoURL != from || gs.BuildPath != "Dockerfile.new" {
		t.Fatalf("source = %s %s, want the newer edit kept", gs.RepoURL, gs.BuildPath)
	}
	if got, _ := secrets.Resolve(t.Context(), key, gitSourceTokenKey); got != healthToken {
		t.Fatal("a skipped app lost its deploy token")
	}
}

func TestRepointBlockedNow_SeesALockSetAfterThePlan(t *testing.T) {
	rt, db, _, _ := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/shop"})
	planned, err := db.GetGitSource(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rt.repointBlockedNow(t.Context(), *planned); err != nil || got != "" {
		t.Fatalf("unchanged app = %q, %v", got, err)
	}
	if err := db.SetAppProtection(t.Context(), "web", "release week", "admin"); err != nil {
		t.Fatal(err)
	}
	if got, err := rt.repointBlockedNow(t.Context(), *planned); err != nil || got != repointLocked {
		t.Fatalf("locked app = %q, %v", got, err)
	}
}

func TestSaveRepoint_FailedSavePutsTheTokenBack(t *testing.T) {
	rt, db, _, secrets := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/shop"})
	key := store.GitSourceSecretsKey("web")
	_ = secrets.SetValue(t.Context(), key, gitSourceTokenKey, healthToken)
	planned, err := db.GetGitSource(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourceBuild(t.Context(), "web", "dockerfile", "Dockerfile.new", "", "", ""); err != nil {
		t.Fatal(err)
	}
	p := repointPlanned{source: *planned, cred: repointCred{kind: gitAuthNone}, row: repointRow{App: "web", NewBranch: "master"}}
	if err := rt.saveRepoint(t.Context(), p, "https://git.example.com/acme/shop", true); !errors.Is(err, store.ErrGitSourceChanged) {
		t.Fatalf("saveRepoint() = %v, want ErrGitSourceChanged", err)
	}
	if got, _ := secrets.Resolve(t.Context(), key, gitSourceTokenKey); got != healthToken {
		t.Fatal("a failed save lost the deploy token")
	}
}

func TestRepoint_AuditsEachMovedApp(t *testing.T) {
	const from, to = "https://github.com/acme/shop", "https://github.com/acme-labs/shop"
	rt, db, cookie, _ := newGitHealthRouter(t, map[string]string{"api": from, "web": from})
	rt.listRemoteRefs = masterRefs
	moveApps(t, rt, cookie, repointRequest{From: from, To: to})
	moved, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{Action: auditActionGitRepoint})
	if err != nil || len(moved) != 2 {
		t.Fatalf("repoint rows = %+v, %v, want one per app", moved, err)
	}
	for _, e := range moved {
		if !strings.Contains(e.Detail, from) || !strings.Contains(e.Detail, to) || !strings.Contains(e.Detail, `"new_branch":"master"`) || !strings.HasSuffix(e.Path, "/git-source/repoint") {
			t.Errorf("row = %s %s", e.Path, e.Detail)
		}
	}
	plans, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{Action: auditActionGitRepointPlan})
	if err != nil || len(plans) != 1 {
		t.Fatalf("plan rows = %+v, %v, want one for the dry run", plans, err)
	}
}

func TestRepoint_HiddenAppsAreNoOracle(t *testing.T) {
	const shared, private = "https://github.com/acme/shop", "https://github.com/acme/private"
	rt, db, _, _ := newGitHealthRouter(t, map[string]string{"web": shared, "secret": shared})
	rt.listRemoteRefs = masterRefs
	token := limitedToken(t, db, []string{AbilityRead, AbilityWriteSensitive}, AbilityRead, "secret")
	hidden := func(req repointRequest) int {
		t.Helper()
		req.To, req.DryRun = "https://github.com/acme-labs/shop", true
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/git-sources/repoint", string(raw), token))
		var out repointResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("plan = %d %s", rec.Code, rec.Body)
		}
		return out.HiddenApps
	}
	if n := hidden(repointRequest{From: shared}); n != 1 {
		t.Errorf("own repository: hidden = %d, want 1", n)
	}
	if n := hidden(repointRequest{From: shared, Apps: []string{"secret"}}); n != 0 {
		t.Errorf("guessed app name: hidden = %d, want 0", n)
	}
	if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "secret", RepoURL: private, Branch: "master"}); err != nil {
		t.Fatal(err)
	}
	if n := hidden(repointRequest{From: private}); n != 0 {
		t.Errorf("guessed repository: hidden = %d, want 0", n)
	}
}

func TestGitSourceHealth_LiveOnlyWithDeployOnTheApp(t *testing.T) {
	rt, db, _, _ := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/web", "api": "https://github.com/acme/api"})
	var mu sync.Mutex
	var asked []string
	rt.listRemoteRefs = func(ctx context.Context, url, token string) (gitRemoteRefs, error) {
		mu.Lock()
		asked = append(asked, url)
		mu.Unlock()
		return masterRefs(ctx, url, token)
	}
	if err := db.SetGitSourcePollResult(t.Context(), "web", time.Now(), "["+gitCauseBranchMissing+"] gone"); err != nil {
		t.Fatal(err)
	}
	token := limitedToken(t, db, []string{AbilityRead, AbilityDeploy}, AbilityDeploy, "web")
	rec := serve(rt, bearerRequest(http.MethodGet, "/api/v1/git-sources/health", "", token))
	var out gitHealthResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("health = %d %s", rec.Code, rec.Body)
	}
	if len(asked) != 1 || asked[0] != "https://github.com/acme/api" {
		t.Errorf("looked up %v, want only the app the caller may deploy", asked)
	}
	if len(out.Groups) != 1 || out.Groups[0].Apps[0].Name != "web" || out.Groups[0].Cause != gitCauseBranchMissing {
		t.Errorf("groups = %+v, want the stored cause of web", out.Groups)
	}
}

func TestRepoint_KeepsTheRecordedConnection(t *testing.T) {
	const from, to = "https://gitlab.example.com/acme/shop", "https://gitlab.example.com/acme-labs/shop"
	for _, tc := range []struct {
		name              string
		token, authorized bool
		blocked           string
	}{
		{name: "beside a saved token", token: true, authorized: true},
		{name: "as the credential", authorized: true},
		{name: "unusable", blocked: repointStaleConnection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, secrets := newGitHealthRouter(t, map[string]string{"web": from})
			rt.listRemoteRefs = masterRefs
			connSecrets := newFakeGitConnSecrets()
			rt.gitConnSecrets = connSecrets
			conn := seedGitConn(t, db, connSecrets, gitProviderGitLab, "gitlab.example.com", "acme", tc.authorized)
			// Manual sources register no webhook, so nothing leaves the test.
			if err := db.SetGitSourceTriggerMode(t.Context(), "web", spec.TriggerModeManual); err != nil {
				t.Fatal(err)
			}
			if err := db.SetGitSourceConnection(t.Context(), "web", conn.ID); err != nil {
				t.Fatal(err)
			}
			if tc.token {
				_ = secrets.SetValue(t.Context(), store.GitSourceSecretsKey("web"), gitSourceTokenKey, healthToken)
			}
			res := moveApps(t, rt, cookie, repointRequest{From: from, To: to})
			if res.Rows[0].Blocked != tc.blocked {
				t.Fatalf("rows = %+v", res.Rows)
			}
			gs, _ := db.GetGitSource(t.Context(), "web")
			if gs.ConnectionID != conn.ID || (gs.RepoURL == to) != (tc.blocked == "") {
				t.Fatalf("source = %s on %q", gs.RepoURL, gs.ConnectionID)
			}
		})
	}
}

func TestRepoint_ListsTheNewRepositoryOncePerCredential(t *testing.T) {
	const from = "https://github.com/acme/shop"
	rt, _, cookie, secrets := newGitHealthRouter(t, map[string]string{"a": from, "b": from, "c": from})
	_ = secrets.SetValue(t.Context(), store.GitSourceSecretsKey("c"), gitSourceTokenKey, healthToken)
	var tokens []string
	rt.listRemoteRefs = func(ctx context.Context, url, token string) (gitRemoteRefs, error) {
		tokens = append(tokens, token)
		return masterRefs(ctx, url, token)
	}
	if code, plan := repoint(t, rt, cookie, repointRequest{From: from, To: "https://github.com/acme-labs/shop", DryRun: true}); code != http.StatusOK || len(plan.Rows) != 3 {
		t.Fatalf("plan = %d %+v", code, plan)
	}
	if len(tokens) != 2 || tokens[0] != "" || tokens[1] != healthToken {
		t.Fatalf("listed %d times, want once without and once with the token", len(tokens))
	}
}

func TestGitSourceHealth_CacheFollowsTheCredential(t *testing.T) {
	rt, _, cookie, secrets := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/web"})
	calls := 0
	rt.listRemoteRefs = func(ctx context.Context, url, token string) (gitRemoteRefs, error) {
		calls++
		return masterRefs(ctx, url, token)
	}
	for i, step := range []struct {
		token string
		want  int
	}{{"first", 1}, {"first", 1}, {"second", 2}} {
		_ = secrets.SetValue(t.Context(), store.GitSourceSecretsKey("web"), gitSourceTokenKey, step.token)
		if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/git-sources/health", "")); rec.Code != http.StatusOK {
			t.Fatalf("health = %d", rec.Code)
		}
		if calls != step.want {
			t.Fatalf("step %d: %d lookups, want %d", i, calls, step.want)
		}
	}
	for key := range rt.gitHealth.entries {
		if strings.Contains(key, "first") || strings.Contains(key, "second") {
			t.Fatal("a cache key holds the credential")
		}
	}
}

func TestPollCause_CountsAnyTokenUsed(t *testing.T) {
	rt, db, _, _ := newGitHealthRouter(t, map[string]string{"web": "https://gitlab.example.com/acme/shop"})
	connSecrets := newFakeGitConnSecrets()
	rt.gitConnSecrets = connSecrets
	conn := seedGitConn(t, db, connSecrets, gitProviderGitLab, "gitlab.example.com", "acme", true)
	if err := db.SetGitSourceConnection(t.Context(), "web", conn.ID); err != nil {
		t.Fatal(err)
	}
	rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) {
		return "", transport.ErrAuthenticationRequired
	}
	rt.pollGitSource(t.Context(), rt.gitPollConfig(t.Context()), newGitPollState(), "web")
	rel, err := db.GetGitSourceReliability(t.Context(), "web")
	if err != nil || pollCause(rel.PollError) != gitCauseLoginRefused {
		t.Fatalf("poll error = %q, %v, want %s", rel.PollError, err, gitCauseLoginRefused)
	}
}

func TestPolledHeadOfTheOldAddressIsDropped(t *testing.T) {
	for _, status := range []string{"success", "failed"} {
		t.Run("ci "+status, func(t *testing.T) {
			rt, db, fake, log := gateWebhookRigSafety(t)
			block := blockGate(fake)
			fake.set(`[{"name":"test","status":"` + status + `"}]`)
			if err := db.NoteGitSourceHead(t.Context(), "web", gateSHA2, time.Now(), false); err != nil {
				t.Fatal(err)
			}
			if err := rt.handlePolledHead(t.Context(), "web", gatedPushSource(), gateSHA); err != nil {
				t.Fatal(err)
			}
			was, err := db.GetGitSource(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			next := *was
			next.RepoURL = "https://gitlab.com/org-labs/web"
			if err := db.RepointGitSource(t.Context(), *was, next, gateSHA3, time.Now()); err != nil {
				t.Fatal(err)
			}
			close(block)
			waitGateBackground(t, rt)
			if rel, _ := db.GetGitSourceReliability(t.Context(), "web"); rel.LastSeenHead != gateSHA3 {
				t.Fatalf("last seen head = %q, want the head of the new address", rel.LastSeenHead)
			}
			if anyCheckout(log, 200*time.Millisecond) {
				t.Fatal("deployed a commit of the old address")
			}
		})
	}
	t.Run("first head", func(t *testing.T) {
		rt, db, _, _ := gateWebhookRigSafety(t)
		old := gatedPushSource()
		old.Branch = "before"
		if err := rt.handlePolledHead(t.Context(), "web", old, gateSHA); err != nil {
			t.Fatal(err)
		}
		if rel, _ := db.GetGitSourceReliability(t.Context(), "web"); rel.LastSeenHead != "" {
			t.Fatalf("last seen head = %q, want none", rel.LastSeenHead)
		}
	})
}

// useAppAccess connects a GitHub App and one GitLab account that lists new/shop.
func useAppAccess(t *testing.T, rt *Router, db *store.DB) store.GitConnection {
	t.Helper()
	appSecrets := newFakeGitHubAppSecrets()
	seedInstalledGitHubApp(t, db, appSecrets)
	rt.githubAppSecrets = appSecrets
	rt.githubAppClient = &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "app-token"}}
	connSecrets := newFakeGitConnSecrets()
	rt.gitConnSecrets = connSecrets
	rt.gitlabAppClient = &fakeGitLabAppClient{projects: []gitlabapp.Project{{
		ID: 1, Name: "shop", PathWithNamespace: "new/shop", HTTPURLToRepo: "https://gitlab.example.com/new/shop",
	}}}
	return seedGitConn(t, db, connSecrets, gitProviderGitLab, "gitlab.example.com", "acme", true)
}

func TestRepoint_NeverGrantsAppAccess(t *testing.T) {
	const hub, lab = "https://github.com/acme/shop", "https://gitlab.example.com/acme/shop"
	for _, tc := range []struct {
		name, from, to  string
		connect, picked bool // the source already uses the account, or the request names it
		blocked         string
	}{
		{name: "public repository", from: "https://git.example.com/acme/shop", to: "https://git.example.com/acme-labs/shop"},
		{name: "github app", from: hub, to: "https://github.com/acme-labs/shop", blocked: repointAppAccessOff},
		{name: "account of the new host", from: hub, to: lab, blocked: repointAppAccessOff},
		{name: "account named in the request", from: lab, to: "https://gitlab.example.com/new/shop", picked: true, blocked: repointAppAccessOff},
		{name: "account already in use", from: lab, to: "https://gitlab.example.com/new/shop", connect: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, _ := newGitHealthRouter(t, map[string]string{"web": tc.from})
			rt.listRemoteRefs = masterRefs
			conn := useAppAccess(t, rt, db)
			if err := errors.Join(db.SetGitSourceTriggerMode(t.Context(), "web", spec.TriggerModeManual), db.SetGitSourceAppAuth(t.Context(), "web", false)); err != nil {
				t.Fatal(err)
			}
			if tc.connect {
				if err := db.SetGitSourceConnection(t.Context(), "web", conn.ID); err != nil {
					t.Fatal(err)
				}
			}
			req := repointRequest{From: tc.from, To: tc.to}
			if tc.picked {
				req.ConnectionID = conn.ID
			}
			res := moveApps(t, rt, cookie, req)
			if res.Rows[0].Blocked != tc.blocked {
				t.Fatalf("rows = %+v, want blocked %q", res.Rows, tc.blocked)
			}
			gs, err := db.GetGitSource(t.Context(), "web")
			if err != nil || gs.AppAuth || (gs.RepoURL == tc.to) != (tc.blocked == "") {
				t.Fatalf("source = %+v, %v", gs, err)
			}
		})
	}
}

func TestGitSourceHealth_NoAppAccessNoAppSuggestion(t *testing.T) {
	const hub, lab = "https://github.com/acme/web", "https://gitlab.example.com/old/shop"
	for _, allowed := range []bool{true, false} {
		rt, db, cookie, _ := newGitHealthRouter(t, map[string]string{"web": hub, "shop": lab})
		useAppAccess(t, rt, db)
		for _, app := range []string{"web", "shop"} {
			if err := db.SetGitSourceAppAuth(t.Context(), app, allowed); err != nil {
				t.Fatal(err)
			}
		}
		var mu sync.Mutex
		used := ""
		rt.listRemoteRefs = func(_ context.Context, url, token string) (gitRemoteRefs, error) {
			if url == hub {
				mu.Lock()
				used = token
				mu.Unlock()
			}
			return gitRemoteRefs{}, transport.ErrRepositoryNotFound
		}
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/git-sources/health", ""))
		var out gitHealthResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("health = %d %s", rec.Code, rec.Body)
		}
		if (used == "app-token") != allowed {
			t.Errorf("app access %v: app token used = %v", allowed, used != "")
		}
		suggested := ""
		for _, g := range out.Groups {
			if g.Apps[0].Name == "shop" {
				suggested = g.SuggestedURL
			}
		}
		if (suggested == "https://gitlab.example.com/new/shop") != allowed {
			t.Errorf("app access %v: suggested %q", allowed, suggested)
		}
	}
}

// expiringSecrets fails like a real store once its context is done, and ends the row's context on the first delete.
type expiringSecrets struct {
	*fakeGitSourceSecrets
	expire context.CancelFunc
}

func (s expiringSecrets) Exists(ctx context.Context, name, key string) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return s.fakeGitSourceSecrets.Exists(ctx, name, key)
}

func (s expiringSecrets) SetValue(ctx context.Context, name, key, value string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.fakeGitSourceSecrets.SetValue(ctx, name, key, value)
}

func (s expiringSecrets) DeleteValue(ctx context.Context, name, key string) error {
	defer s.expire()
	return s.fakeGitSourceSecrets.DeleteValue(ctx, name, key)
}

func TestSaveRepoint_RestoresTheTokenAfterItsTimeRanOut(t *testing.T) {
	rt, db, _, secrets := newGitHealthRouter(t, map[string]string{"web": "https://github.com/acme/shop"})
	key := store.GitSourceSecretsKey("web")
	_ = secrets.SetValue(t.Context(), key, gitSourceTokenKey, healthToken)
	planned, err := db.GetGitSource(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rt.gitSourceSecrets = expiringSecrets{fakeGitSourceSecrets: secrets, expire: cancel}
	p := repointPlanned{source: *planned, cred: repointCred{kind: gitAuthNone}, row: repointRow{App: "web", NewBranch: "master"}}
	if err := rt.saveRepoint(ctx, p, "https://git.example.com/acme/shop", true); err == nil {
		t.Fatal("saveRepoint() = nil, want the expired row to fail")
	}
	if got, _ := secrets.Resolve(t.Context(), key, gitSourceTokenKey); got != healthToken {
		t.Fatal("the deploy token was not put back")
	}
}

func TestCIGate_SkipsWhenTheSourceMovedMeanwhile(t *testing.T) {
	for name, change := range map[string]func(ctx context.Context, db *store.DB, gs store.GitSource) error{
		"address changed": func(ctx context.Context, db *store.DB, gs store.GitSource) error {
			gs.RepoURL = "https://gitlab.example.com/org-labs/web"
			return db.SaveGitSource(ctx, gs)
		},
		"branch changed": func(ctx context.Context, db *store.DB, gs store.GitSource) error {
			gs.Branch = "trunk"
			return db.SaveGitSource(ctx, gs)
		},
		"disconnected": func(ctx context.Context, db *store.DB, gs store.GitSource) error {
			return db.DeleteGitSource(ctx, gs.ServiceName)
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, fake, log := gateWebhookRigSafety(t)
			block := blockGate(fake)
			fake.set(`[{"name":"test","status":"success"}]`)
			if status, msg := rt.processGitPushWebhookPayload(t.Context(), "web", gatedPushSource(), gitLabPushBody("refs/heads/main", gateSHA, ""), http.Header{}); status != http.StatusAccepted {
				t.Fatalf("push = %d %q", status, msg)
			}
			was, err := db.GetGitSource(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			if err := change(t.Context(), db, *was); err != nil {
				t.Fatal(err)
			}
			close(block)
			waitGateBackground(t, rt)
			attempts, err := db.ListDeployAttempts(t.Context(), "web")
			if err != nil || len(attempts) != 1 || !strings.Contains(attempts[0].Error, "while CI ran") {
				t.Fatalf("attempts = %+v, %v, want one skip that names the change", attempts, err)
			}
			if anyCheckout(log, 200*time.Millisecond) {
				t.Fatal("deployed a commit of the old source")
			}
		})
	}
}

func TestGitDeploy_CredentialStaysWithTheSavedAddress(t *testing.T) {
	const old, next = "https://github.com/acme/shop", "https://git.example.com/acme/shop"
	rt, db, _, secrets := newGitHealthRouter(t, map[string]string{"web": next})
	_ = secrets.SetValue(t.Context(), store.GitSourceSecretsKey("web"), gitSourceTokenKey, healthToken)
	rt.builder = &fakeBuilder{tag: "web:x"}
	fetched := map[string]string{}
	rt.gitSourceFetch = func(_ context.Context, url, _, token string) (string, func(), error) {
		fetched[url] = token
		return "", nil, errors.New("fetch stubbed")
	}
	started := store.GitSource{ServiceName: "web", RepoURL: old, Branch: "master", BuildType: "dockerfile"}
	if status, msg := rt.deployFromGitSource(t.Context(), "web", started, healthSHA, healthSHA, nil); status != http.StatusConflict || !strings.Contains(msg, errGitSourceMoved.Error()) {
		t.Fatalf("deploy = %d %q, want 409", status, msg)
	}
	if _, _, status, _ := rt.fetchRepoComposeMeta(t.Context(), "web", started, healthSHA); status != http.StatusConflict {
		t.Fatalf("compose fetch = %d, want 409", status)
	}
	if _, err := rt.pinTagSHA(t.Context(), "web", old, "v1"); !errors.Is(err, errGitSourceMoved) {
		t.Fatalf("pinTagSHA() = %v, want errGitSourceMoved", err)
	}
	if len(fetched) != 0 {
		t.Fatalf("fetched %d addresses, want none", len(fetched))
	}
	attempts, err := db.ListDeployAttempts(t.Context(), "web")
	if err != nil || len(attempts) != 1 || !strings.Contains(attempts[0].Error, errGitSourceMoved.Error()) {
		t.Fatalf("attempts = %+v, %v, want the refusal recorded", attempts, err)
	}
	// Another branch or spelling of the saved address is still the app's own source.
	started.RepoURL, started.Branch = next+".git", "release"
	rt.deployFromGitSource(t.Context(), "web", started, healthSHA, healthSHA, nil)
	if fetched[next+".git"] != healthToken {
		t.Fatal("a deploy of the saved address lost its token")
	}
}
