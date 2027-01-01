package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/proxyrepo"
	"github.com/glincker/levelrail/internal/proxyroutes"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const proxyTestCommit = "0123456789abcdef0123456789abcdef01234567"

type proxyRepoEnv struct {
	rt      *Router
	db      *store.DB
	root    *http.Cookie
	dir     string
	fetches *atomic.Int32
	secrets *fakeGitSourceSecrets
}

func newProxyRepoEnv(t *testing.T) *proxyRepoEnv {
	t.Helper()
	db := openTestDB(t)
	secrets := newFakeGitSourceSecrets()
	rt := NewRouter(slog.New(slog.DiscardHandler), testBrand(), db, WithGitSourceSecrets(secrets))
	env := &proxyRepoEnv{rt: rt, db: db, dir: t.TempDir(), fetches: &atomic.Int32{}, secrets: secrets}
	if err := os.WriteFile(filepath.Join(env.dir, "routes.yml"), []byte("http:\n  routers: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt.proxyRepos().service.Fetch = func(context.Context, proxyrepo.Repo) (proxyrepo.Checkout, error) {
		env.fetches.Add(1)
		return proxyrepo.Checkout{Dir: env.dir, Commit: proxyTestCommit, Cleanup: func() {}}, nil
	}
	admin := storeUserWithAbilitiesForTest(t, db, "root@example.test", []string{AbilityRoot})
	env.root = sessionCookieForTest(t, rt, admin.ID)
	return env
}

func (e *proxyRepoEnv) call(t *testing.T, cookie *http.Cookie, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
	return rec
}

const proxyRepoBody = `{"name":"edge","repo_url":"https://git.example.invalid/org/proxy.git","engine":"traefik","target":"office edge"}`

func (e *proxyRepoEnv) connect(t *testing.T) {
	t.Helper()
	if rec := e.call(t, e.root, http.MethodPost, "/api/v1/proxy-repos", proxyRepoBody); rec.Code != http.StatusCreated {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProxyRepoNeedsRoot(t *testing.T) {
	env := newProxyRepoEnv(t)
	env.connect(t)
	writer := storeUserWithAbilitiesForTest(t, env.db, "dev@example.test", []string{AbilityWrite, AbilityRead})
	cookie := sessionCookieForTest(t, env.rt, writer.ID)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/proxy-repos", ""},
		{http.MethodPost, "/api/v1/proxy-repos", strings.Replace(proxyRepoBody, "edge", "other", 1)},
		{http.MethodGet, "/api/v1/proxy-repos/edge", ""},
		{http.MethodDelete, "/api/v1/proxy-repos/edge", ""},
		{http.MethodPost, "/api/v1/proxy-repos/edge/check", ""},
		{http.MethodGet, "/api/v1/proxy-repos/edge/releases", ""},
	} {
		if rec := env.call(t, cookie, c.method, c.path, c.body); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("%s %s without root = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	repos, err := env.db.ListProxyRepos(t.Context())
	if err != nil || len(repos) != 1 || env.fetches.Load() != 0 {
		t.Fatalf("repos %d fetches %d err %v: a refused call changed state", len(repos), env.fetches.Load(), err)
	}
}

func TestCheckOnlyNeverTouchesTarget(t *testing.T) {
	env := newProxyRepoEnv(t)
	env.connect(t)
	before, err := os.ReadFile(filepath.Join(env.dir, "routes.yml"))
	if err != nil {
		t.Fatal(err)
	}
	rec := env.call(t, env.root, http.MethodPost, "/api/v1/proxy-repos/edge/check", "")
	var rel proxyReleaseView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rel) != nil {
		t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
	}
	// Traefik has no validate command, so a file that parses is not a pass.
	if rel.Commit != proxyTestCommit || rel.Verdict != string(proxyrepo.VerdictCouldNotCheck) {
		t.Fatalf("release = %+v", rel)
	}
	if state, _ := proxyReleaseStatus(proxyrepo.Release{Verdict: proxyrepo.VerdictCouldNotCheck}); state == "success" {
		t.Fatal("a check that could not run was reported as success")
	}
	after, err := os.ReadFile(filepath.Join(env.dir, "routes.yml"))
	entries, dirErr := os.ReadDir(env.dir)
	if err != nil || dirErr != nil || string(after) != string(before) || len(entries) != 1 {
		t.Fatalf("checkout changed: %v %v %d entries", err, dirErr, len(entries))
	}
	routes, err := env.db.ListProxyRouteStatus(t.Context())
	if err != nil || len(routes) != 0 {
		t.Fatalf("a check created proxy routes: %v %v", routes, err)
	}
	// A second check inside the minimum gap is refused without fetching.
	if rec := env.call(t, env.root, http.MethodPost, "/api/v1/proxy-repos/edge/check", ""); rec.Code != http.StatusTooManyRequests || env.fetches.Load() != 1 {
		t.Fatalf("repeat check = %d fetches %d", rec.Code, env.fetches.Load())
	}
}

const proxyPushBody = `{"ref":"refs/heads/main","after":"` + proxyTestCommit + `","head_commit":{"author":{"name":"Dana"}}}`

func (e *proxyRepoEnv) push(t *testing.T, name, secret, delivery string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(proxyPushBody))
	r.SetPathValue("name", name)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(proxyPushBody))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-GitHub-Event", "push")
	r.Header.Set("X-GitHub-Delivery", delivery)
	r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	e.rt.handleProxyRepoWebhook(rec, r)
	return rec
}

// hook sends a push and waits for the check it started.
func (e *proxyRepoEnv) hook(t *testing.T, name, secret, delivery string) *httptest.ResponseRecorder {
	t.Helper()
	rec := e.push(t, name, secret, delivery)
	e.rt.proxyRepos().wg.Wait()
	return rec
}

// age makes the last check of every repository an hour old.
func (e *proxyRepoEnv) age(t *testing.T) {
	t.Helper()
	repos, err := e.db.ListProxyRepos(t.Context())
	for _, r := range repos {
		err = errors.Join(err, e.db.SetProxyRepoChecked(t.Context(), r.ID, r.LastCommit, "", time.Now().Add(-time.Hour)))
	}
	if err != nil {
		t.Fatal(err)
	}
}

// connected returns the saved repository after giving it a webhook secret.
func (e *proxyRepoEnv) connected(t *testing.T, secret string) proxyrepo.Repo {
	t.Helper()
	e.connect(t)
	repo, ok, err := e.db.GetProxyRepo(t.Context(), "edge")
	if err != nil || !ok {
		t.Fatalf("load = %v %v", ok, err)
	}
	if err := e.secrets.SetValue(t.Context(), proxyRepoSecretsKey(repo.ID), proxyRepoWebhookSecretKey, secret); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestRunningCheckIsNotRepeated(t *testing.T) {
	env := newProxyRepoEnv(t)
	repo := env.connected(t, "s1")
	svc := env.rt.proxyRepos().service
	check := func() *httptest.ResponseRecorder {
		return env.call(t, env.root, http.MethodPost, "/api/v1/proxy-repos/edge/check", "")
	}
	release, err := svc.Reserve(t.Context(), repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := check(); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already running") {
		t.Fatalf("second manual check = %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.hook(t, "edge", "s1", "d-1"); !strings.Contains(rec.Body.String(), "already_running") {
		t.Fatalf("webhook during a check = %s", rec.Body.String())
	}
	release()
	for _, id := range []string{"x", "y"} {
		defer func(release func(), err error) { release() }(svc.Reserve(t.Context(), id))
	}
	if rec := check(); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("check over the limit = %d", rec.Code)
	}
	if rec := env.hook(t, "edge", "s1", "d-1"); !strings.Contains(rec.Body.String(), "busy") || env.fetches.Load() != 0 {
		t.Fatalf("webhook over the limit = %s fetches %d", rec.Body.String(), env.fetches.Load())
	}
}

func TestSkippedPushCanBeSentAgain(t *testing.T) {
	env := newProxyRepoEnv(t)
	repo := env.connected(t, "s1")
	if err := env.db.SetProxyRepoChecked(t.Context(), repo.ID, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := env.hook(t, "edge", "s1", "d-1"); !strings.Contains(rec.Body.String(), "checked_recently") || env.fetches.Load() != 0 {
		t.Fatalf("push in the cooldown = %s", rec.Body.String())
	}
	env.age(t)
	if rec := env.hook(t, "edge", "s1", "d-1"); !strings.Contains(rec.Body.String(), "queued") || env.fetches.Load() != 1 {
		t.Fatalf("same push later = %s fetches %d", rec.Body.String(), env.fetches.Load())
	}
}

func TestDueChecksRunAFewAtATimeAndBackOff(t *testing.T) {
	env := newProxyRepoEnv(t)
	for _, name := range []string{"edge", "b", "c", "d", "e"} {
		body := strings.Replace(proxyRepoBody, `"edge"`, `"`+name+`"`, 1)
		if rec := env.call(t, env.root, http.MethodPost, "/api/v1/proxy-repos", body); rec.Code != http.StatusCreated {
			t.Fatalf("connect %s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	entered, leave := make(chan string, 5), make(chan struct{})
	var running, peak atomic.Int32
	env.rt.proxyRepos().service.Fetch = func(_ context.Context, r proxyrepo.Repo) (proxyrepo.Checkout, error) {
		if n := running.Add(1); n > 2 {
			peak.Store(n)
		}
		defer running.Add(-1)
		entered <- r.Name
		<-leave
		return proxyrepo.Checkout{}, proxyrepo.ErrAccessDenied
	}
	start := time.Now()
	done := make(chan struct{})
	go func() { env.rt.checkDueProxyRepos(t.Context(), start); close(done) }()
	seen := map[string]bool{<-entered: true, <-entered: true} // both wait, so two really overlap
	close(leave)
	<-done
	for range 3 {
		seen[<-entered] = true
	}
	if len(seen) != 5 || peak.Load() != 0 {
		t.Fatalf("checked %v with a peak of %d, want all five, two at a time", seen, peak.Load())
	}
	env.rt.checkDueProxyRepos(t.Context(), start.Add(6*time.Minute))
	if len(entered) != 0 {
		t.Fatalf("%d failing repositories were fetched again after one interval", len(entered))
	}
	env.rt.checkDueProxyRepos(t.Context(), start.Add(11*time.Minute))
	if len(entered) != 5 {
		t.Fatalf("%d repositories retried after the longer wait, want 5", len(entered))
	}
}

func TestShutdownEndsRunningProxyChecks(t *testing.T) {
	env := newProxyRepoEnv(t)
	env.connected(t, "s1")
	ended := make(chan struct{})
	env.rt.proxyRepos().service.Fetch = func(ctx context.Context, _ proxyrepo.Repo) (proxyrepo.Checkout, error) {
		<-ctx.Done()
		close(ended)
		return proxyrepo.Checkout{}, ctx.Err()
	}
	if rec := env.push(t, "edge", "s1", "d-1"); !strings.Contains(rec.Body.String(), "queued") {
		t.Fatalf("push = %s", rec.Body.String())
	}
	if !env.rt.ShutdownProxyRepos(t.Context()) {
		t.Fatal("shutdown did not finish")
	}
	select {
	case <-ended:
	default:
		t.Fatal("shutdown returned while the check was still running")
	}
	if rec := env.push(t, "edge", "s1", "d-2"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("push during shutdown = %d", rec.Code)
	}
}

type failingDeleteSecrets struct{ *fakeGitSourceSecrets }

func (failingDeleteSecrets) DeleteAll(context.Context, string) error { return errors.New("locked") }

func TestDeleteProxyRepoRemovesItsSecret(t *testing.T) {
	env := newProxyRepoEnv(t)
	repo := env.connected(t, "s1")
	if err := env.secrets.SetValue(t.Context(), proxyRepoSecretsKey("other"), proxyRepoWebhookSecretKey, "s2"); err != nil {
		t.Fatal(err)
	}
	env.rt.gitSourceSecrets = failingDeleteSecrets{env.secrets}
	if rec := env.call(t, env.root, http.MethodDelete, "/api/v1/proxy-repos/edge", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete with failing secrets = %d", rec.Code)
	}
	if _, ok, err := env.db.GetProxyRepo(t.Context(), repo.ID); !ok || err != nil {
		t.Fatalf("the repository was lost on a failed delete: %v %v", ok, err)
	}
	env.rt.gitSourceSecrets = env.secrets
	if rec := env.call(t, env.root, http.MethodDelete, "/api/v1/proxy-repos/edge", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if v, _ := env.secrets.Resolve(t.Context(), proxyRepoSecretsKey(repo.ID), proxyRepoWebhookSecretKey); v != "" {
		t.Fatal("the webhook secret outlived its repository")
	}
	if v, err := env.secrets.Resolve(t.Context(), proxyRepoSecretsKey("other"), proxyRepoWebhookSecretKey); v != "s2" || err != nil {
		t.Fatalf("another repository lost its secret: %q %v", v, err)
	}
}

func TestWebhookReplayIgnored(t *testing.T) {
	env := newProxyRepoEnv(t)
	env.connect(t)
	rec := httptest.NewRecorder()
	rot := authedRequest(t, env.root, http.MethodPost, "/", "")
	rot.SetPathValue("name", "edge")
	env.rt.handleRotateProxyRepoWebhookSecret(rec, rot)
	var out struct{ Secret string }
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Secret) != 64 {
		t.Fatalf("rotate = %d", rec.Code)
	}
	if rec := env.hook(t, "edge", "wrong", "d-0"); rec.Code != http.StatusNotFound || env.fetches.Load() != 0 {
		t.Fatalf("bad signature = %d fetches %d", rec.Code, env.fetches.Load())
	}
	if rec := env.hook(t, "missing", out.Secret, "d-0"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown repository = %d", rec.Code)
	}
	if rec := env.hook(t, "edge", out.Secret, "d-1"); rec.Code != http.StatusAccepted || env.fetches.Load() != 1 {
		t.Fatalf("first delivery = %d %s fetches %d", rec.Code, rec.Body.String(), env.fetches.Load())
	}
	// The same signed body under a new delivery id is still a replay.
	for _, id := range []string{"d-1", "d-2"} {
		env.age(t)
		rec := env.hook(t, "edge", out.Secret, id)
		if !strings.Contains(rec.Body.String(), "replay") || env.fetches.Load() != 1 {
			t.Fatalf("replay %s = %d %s fetches %d", id, rec.Code, rec.Body.String(), env.fetches.Load())
		}
	}
	latest := env.call(t, env.root, http.MethodGet, "/api/v1/proxy-repos/edge", "")
	if !strings.Contains(latest.Body.String(), `"author":"Dana"`) || !strings.Contains(latest.Body.String(), `"trigger":"webhook"`) {
		t.Fatalf("release = %s", latest.Body.String())
	}
}

func TestProxyRepoCreateRefusesBadBodies(t *testing.T) {
	env := newProxyRepoEnv(t)
	for name, body := range map[string]string{
		"unknown field":       strings.Replace(proxyRepoBody, `"target"`, `"nope":1,"target"`, 1),
		"body over the limit": strings.Replace(proxyRepoBody, "office edge", strings.Repeat("a", 16<<10), 1),
	} {
		rec := env.call(t, env.root, http.MethodPost, "/api/v1/proxy-repos", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid request body") {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// rootAgentUnderApproval mints a root agent whose destructive calls wait for admin, who has stepped up.
func rootAgentUnderApproval(t *testing.T, rt *Router, db *store.DB, admin *http.Cookie) string {
	t.Helper()
	if err := db.UpdateAIControlSettings(t.Context(), store.AIControlModeAdmin, []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	token, _, err := MintAgentAPIToken(t.Context(), db, "proxy-agent", []string{AbilityRoot}, nil, agentIdentity{Name: "claude"}, "")
	if err != nil {
		t.Fatal(err)
	}
	grantApprovalStepUp(t, rt, admin, "")
	return token
}

// holdApproveRetry checks that a call changes nothing until admin approves it, then runs exactly once.
func holdApproveRetry(t *testing.T, rt *Router, admin *http.Cookie, token, method, path, body string, want int, state func() string) {
	t.Helper()
	held := func() heldActionResponse {
		t.Helper()
		rec := gateDo(rt, method, path, token, body)
		var h heldActionResponse
		if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &h) != nil || !h.Held || h.ApprovalID == "" {
			t.Fatalf("%s %s was not held: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return h
	}
	before := state()
	h := held()
	if got := state(); got != before {
		t.Fatalf("%s %s changed state while held: %s, was %s", method, path, got, before)
	}
	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("%s %s approve = %d %s", method, path, r.Code, r.Body.String())
	}
	if r := gateDo(rt, method, path, token, body); r.Code != want {
		t.Fatalf("%s %s approved retry = %d %s, want %d", method, path, r.Code, r.Body.String(), want)
	}
	if got := state(); got == before {
		t.Fatalf("%s %s approved retry did nothing", method, path)
	}
	if next := held(); next.ApprovalID == h.ApprovalID {
		t.Fatalf("%s %s reused its approval", method, path)
	}
}

func TestAgentProxyRepoChangesAreHeld(t *testing.T) {
	env := newProxyRepoEnv(t)
	token := rootAgentUnderApproval(t, env.rt, env.db, env.root)
	state := func() string {
		repos, err := env.db.ListProxyRepos(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(len(repos), env.fetches.Load(), env.secrets.setCalls)
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v1/proxy-repos", proxyRepoBody, http.StatusCreated},
		{http.MethodPost, "/api/v1/proxy-repos/edge/check", "", http.StatusOK},
		{http.MethodPost, "/api/v1/proxy-repos/edge/webhook-secret/rotate", "", http.StatusOK},
		{http.MethodDelete, "/api/v1/proxy-repos/edge", "", http.StatusOK},
	} {
		holdApproveRetry(t, env.rt, env.root, token, c.method, c.path, c.body, c.want, state)
	}
}

func TestAgentProxyRepoApprovalNamesLaterChecks(t *testing.T) {
	env := newProxyRepoEnv(t)
	token := rootAgentUnderApproval(t, env.rt, env.db, env.root)
	rec := gateDo(env.rt, http.MethodPost, "/api/v1/proxy-repos", token, proxyRepoBody)
	var h heldActionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil || !h.Held {
		t.Fatalf("not held: %d %s", rec.Code, rec.Body.String())
	}
	a, err := env.db.GetDeployApproval(t.Context(), h.ApprovalID)
	if err != nil || !strings.Contains(a.Reason, "later interval and webhook checks fetch this repository and run without further approval") {
		t.Errorf("reason = %q, %v", a.Reason, err)
	}
}

func TestAgentProxyInstallAndCertRetryAreHeld(t *testing.T) {
	env := newProxyTestEnv(t)
	token := rootAgentUnderApproval(t, env.rt, env.db, env.cookie)
	retries := 0
	env.rt.proxyIntegration.retryCert = func(context.Context, string, time.Duration) error { retries++; return nil }
	const base = "/api/v1/system/proxy-integration"
	if code, body := env.do(t, http.MethodPost, base+"/setup", `{"confirm":true}`); code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, body)
	}
	for _, c := range []struct {
		path, body string
		held       bool
	}{
		{"/install", `{"confirm":true}`, true},
		{"/install", `{"CONFIRM":true}`, true},
		{"/install", `{"confirm":false,"confirm":true}`, true},
		{"/install", `{"confirm":"yes"}`, true},
		{"/install", `not json`, true},
		{"/install", ``, true},
		{"/install", `{}`, false},
		{"/install", `{"confirm":false}`, false},
		{"/verify?retry=1", ``, true},
		{"/verify?domain=app.example.com&retry=1", ``, true},
		{"/verify?domain=app.example.com&retry=0", ``, false},
		{"/verify?domain=app.example.com", ``, false},
		{"/verify", ``, false},
	} {
		rec := gateDo(env.rt, http.MethodPost, base+c.path, token, c.body)
		if held := rec.Code == http.StatusAccepted; held != c.held {
			t.Errorf("%s %s: %d %s, want held %v", c.path, c.body, rec.Code, rec.Body.String(), c.held)
		}
	}
	if retries != 0 {
		t.Fatalf("held retries ran %d times", retries)
	}
	holdApproveRetry(t, env.rt, env.cookie, token, http.MethodPost, base+"/verify?domain=app.example.com&retry=1&again=1", "", http.StatusOK,
		func() string { return fmt.Sprint(retries) })
}

func TestAgentProxyCheckIsHeld(t *testing.T) {
	env, targets := newProxyCheckEnv(t, proxyroutes.ProbeResult{Reachable: true, StatusCode: 200, CertTrusted: true, Delivered: true})
	token := rootAgentUnderApproval(t, env.rt, env.db, env.cookie)
	holdApproveRetry(t, env.rt, env.cookie, token, http.MethodPost, proxyCheckPath, `{"provider":"caddy","address":"edge.lan"}`, http.StatusOK,
		func() string { return fmt.Sprint(len(*targets), inUseProxy(t, env).InUse != nil) })
}
