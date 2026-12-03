// Abuse proofs against the real router over real HTTP: failed bearer
// throttling, oversized and deeply nested bodies, login brute force, tenant
// tokens on instance routes and a badly signed webhook. In process, with the
// fake builder only, so no Docker or real host is involved.
package e2e

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const (
	e2eAbuseAdminUsername = "e2e-abuse-admin"
	e2eAbuseAdminPassword = "e2e-abuse-correct-horse" //nolint:gosec // test fixture credential, not a real secret
)

type abuseEnv struct {
	db    *store.DB
	ts    *httptest.Server
	admin *http.Client
}

func newAbuseEnv(t *testing.T) *abuseEnv {
	t.Helper()
	db := openLiveStore(t)
	b := &brand.Brand{Name: "E2E Test Platform", BinaryName: "e2e-test-platform"}
	ts := newE2ETestServer(t, api.NewRouter(discardTestLogger(), b, db))
	if err := api.BootstrapAdmin(context.Background(), db, e2eAbuseAdminUsername, e2eAbuseAdminPassword); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	return &abuseEnv{db: db, ts: ts, admin: loginE2EClient(t, ts.URL, e2eAbuseAdminUsername, e2eAbuseAdminPassword)}
}

func (e *abuseEnv) saveToken(t *testing.T, id, plain, owner string, abilities []string) {
	t.Helper()
	err := e.db.SaveAPIToken(context.Background(), store.APIToken{
		ID: id, Name: id, TokenHash: tokenhash.Sum(plain), Abilities: abilities, CreatedAt: time.Now(), OwnerUserID: owner,
	})
	if err != nil {
		t.Fatalf("SaveAPIToken(%s) error = %v", id, err)
	}
}

func bearerGet(t *testing.T, base, path, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+path, nil) //nolint:noctx // loopback test helper
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: e2eHTTPTimeout}).Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestAbuse_Live_FailedBearerThrottleAndAnomalyFeed(t *testing.T) {
	e := newAbuseEnv(t)
	status, body := requestJSON(t, e.admin, http.MethodPut, e.ts.URL+"/api/v1/settings/runtime/api.rate_limit_failed_auth_rpm", `{"value":5,"confirm_weakening":true}`)
	if status != http.StatusOK {
		t.Fatalf("set failed auth rpm: status = %d, body = %s", status, body)
	}
	const good = "rl-e2e-good-token" //nolint:gosec // fake fixture
	e.saveToken(t, "tok_abuse_good", good, "", []string{api.AbilityRead})

	for i := 0; i < 5; i++ {
		if got := bearerGet(t, e.ts.URL, "/api/v1/apps", "rl-bad-"+strconv.Itoa(i)).StatusCode; got != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i, got)
		}
	}
	resp := bearerGet(t, e.ts.URL, "/api/v1/apps", "rl-bad-9")
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("throttled: status = %d, Retry-After = %q, want 429 with header", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	if got := bearerGet(t, e.ts.URL, "/api/v1/apps", good).StatusCode; got != http.StatusOK {
		t.Fatalf("good token while another client is throttled: status = %d, want 200", got)
	}

	status, body = requestJSON(t, e.admin, http.MethodGet, e.ts.URL+"/api/v1/attention/feed", "")
	if status != http.StatusOK || !strings.Contains(string(body), "bearer_ip") {
		t.Fatalf("attention feed: status = %d, want a bearer_ip anomaly, body = %.400s", status, body)
	}
	if strings.Contains(string(body), "rl-bad-") {
		t.Fatalf("attention feed leaks the presented token: %.400s", body)
	}
}

func TestAbuse_Live_OversizedAndNestedBodiesRejected(t *testing.T) {
	e := newAbuseEnv(t)
	huge := `{"name":"` + strings.Repeat("a", 8<<20) + `"}`
	nested := strings.Repeat("[", 50000) + strings.Repeat("]", 50000)
	for _, path := range []string{"/api/v1/projects", "/api/v1/tags", "/api/v1/auth/tokens"} {
		for name, payload := range map[string]string{"oversized": huge, "nested": nested} {
			status, body := requestJSON(t, e.admin, http.MethodPost, e.ts.URL+path, payload)
			if status < 400 || status >= 500 {
				t.Errorf("%s %s: status = %d, want 4xx, body = %.200s", name, path, status, body)
			}
		}
	}
	if projects, err := e.db.ListProjects(context.Background()); err != nil || len(projects) != 0 {
		t.Errorf("projects after rejected bodies = %d (err %v), want 0", len(projects), err)
	}
}

func TestAbuse_Live_LoginBruteForceLimited(t *testing.T) {
	e := newAbuseEnv(t)
	login := func(user, pass string) (int, http.Header) {
		req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/api/v1/auth/login", bytes.NewBufferString(`{"username":"`+user+`","password":"`+pass+`"}`)) //nolint:noctx // loopback test helper
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: e2eHTTPTimeout}).Do(req)
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header
	}
	limited := false
	for i := 0; i < 8 && !limited; i++ {
		status, hdr := login(e2eAbuseAdminUsername, "wrong-"+strconv.Itoa(i))
		if status == http.StatusTooManyRequests {
			limited = hdr.Get("Retry-After") != ""
		} else if status != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: status = %d, want 401 or 429", i, status)
		}
	}
	if !limited {
		t.Fatal("8 wrong passwords never produced a 429 with Retry-After")
	}
	if status, _ := login(e2eAbuseAdminUsername, e2eAbuseAdminPassword); status != http.StatusTooManyRequests {
		t.Fatalf("correct password while locked: status = %d, want 429", status)
	}
}

func TestAbuse_Live_TenantTokenCannotReachInstanceRoutes(t *testing.T) {
	e := newAbuseEnv(t)
	ctx := context.Background()
	if err := e.db.SaveOrganization(ctx, store.Organization{ID: "org-abuse", Name: "org-abuse", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatalf("SaveOrganization: %v", err)
	}
	abilities := store.TeamRoleAbilities(store.TeamRoleDeveloper)
	if err := e.db.CreateUser(ctx, store.User{
		ID: "user_abuse_tenant", Email: "tenant@abuse.test", DisplayName: "tenant", Abilities: abilities,
		CreatedAt: time.Now(), TeamID: "org-abuse", TeamRole: store.TeamRoleDeveloper,
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	const tenant = "rl-e2e-tenant-token" //nolint:gosec // fake fixture
	e.saveToken(t, "tok_abuse_tenant", tenant, "user_abuse_tenant", abilities)

	paths := []string{
		"/api/v1/dns/zones", "/api/v1/dns/queries", "/api/v1/log-archive/policies", "/api/v1/node-pools", "/api/v1/firewall-rules",
		"/api/v1/registry-credentials", "/api/v1/backup-targets", "/api/v1/certificates", "/api/v1/images", "/api/v1/settings/runtime",
	}
	for _, p := range paths {
		if got := bearerGet(t, e.ts.URL, p, tenant).StatusCode; got != http.StatusForbidden {
			t.Errorf("tenant token GET %s: status = %d, want 403", p, got)
		}
	}
}

func TestAbuse_Live_BadWebhookSignatureDoesNotDeploy(t *testing.T) {
	key, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey() error = %v", err)
	}
	db := openLiveStore(t)
	builder := &gitPushBuilder{}
	b := &brand.Brand{Name: "E2E Test Platform", BinaryName: "e2e-test-platform"}
	ts := newE2ETestServer(t, api.NewRouter(discardTestLogger(), b, db, api.WithGitSourceSecrets(secrets.NewManager(db, key)), api.WithBuilder(builder)))
	if err := api.BootstrapAdmin(context.Background(), db, e2eAbuseAdminUsername, e2eAbuseAdminPassword); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	admin := loginE2EClient(t, ts.URL, e2eAbuseAdminUsername, e2eAbuseAdminPassword)
	const app = "levelrail-test-e2e-abuse-hook"
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: app, Image: "nginx:abuse", Port: 8080}); err != nil {
		t.Fatalf("SaveDesiredService: %v", err)
	}
	status, body := requestJSON(t, admin, http.MethodPut, ts.URL+"/api/v1/apps/"+app+"/git-source", `{"repo_url":"https://git.example.invalid/x.git","branch":"main","build_type":"dockerfile"}`)
	if status != http.StatusCreated {
		t.Fatalf("connect git source: status = %d, body = %s", status, body)
	}

	payload := []byte(`{"ref":"refs/heads/main","after":"0123456789abcdef0123456789abcdef01234567","repository":{"clone_url":"https://git.example.invalid/x.git"}}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/webhooks/github/"+app, bytes.NewReader(payload)) //nolint:noctx // loopback test helper
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256="+signHMAC("not-the-real-secret", payload))
	resp, err := (&http.Client{Timeout: e2eHTTPTimeout}).Do(req)
	if err != nil {
		t.Fatalf("webhook: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad signature: status = %d, want 401", resp.StatusCode)
	}
	time.Sleep(500 * time.Millisecond) // a wrongly accepted push would build asynchronously
	builder.mu.Lock()
	calls := builder.calls
	builder.mu.Unlock()
	if calls != 0 {
		t.Fatalf("builder calls = %d, want 0 after a bad signature", calls)
	}
}
