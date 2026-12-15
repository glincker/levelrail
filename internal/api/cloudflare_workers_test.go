package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// workersFake is an account with script "api" (ad02 live, ad01 older) and Pages project "site" (ab02 live).
func workersFake(t *testing.T, posts *[]string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		p := r.URL.Path
		if r.Method == http.MethodPost {
			*posts = append(*posts, p)
		}
		switch {
		case p == "/accounts/acc1/workers/scripts":
			ok(`[{"id":"api","modified_on":"2026-12-10T00:00:00Z","usage_model":"standard"}]`)
		case p == "/accounts/acc1/workers/domains":
			ok(`[{"id":"d1","hostname":"api.example.com","service":"api","zone_id":"` + testZone + `"}]`)
		case p == "/zones":
			ok(`[{"id":"` + testZone + `"}]`)
		case strings.HasSuffix(p, "/workers/routes"):
			ok(`[{"id":"r1","pattern":"example.com/api/*","script":"api"}]`)
		case p == "/accounts/acc1/workers/scripts/api/deployments" && r.Method == http.MethodGet:
			ok(`{"deployments":[{"id":"ad01","created_on":"2026-12-01T00:00:00Z","author_email":"a@x.test","annotations":{"workers/message":"first"},"versions":[{"version_id":"v1","percentage":100}]},{"id":"ad02","created_on":"2026-12-02T00:00:00Z","author_email":"b@x.test","annotations":{"workers/message":"second"},"versions":[{"version_id":"v2","percentage":100}]}]}`)
		case p == "/accounts/acc1/workers/scripts/api/deployments" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":1,"message":"boom"}]}`)
		case p == "/accounts/acc1/pages/projects":
			ok(`[{"name":"site","subdomain":"site.pages.dev","production_branch":"main","domains":["site.example.com"],"latest_deployment":{"id":"ab02","environment":"production","created_on":"2026-12-02T00:00:00Z","url":"https://ab02.site.pages.dev","latest_stage":{"status":"success"},"deployment_trigger":{"metadata":{"branch":"main","commit_hash":"abc","commit_message":"m"}}}}]`)
		case p == "/accounts/acc1/pages/projects/site":
			ok(`{"name":"site","canonical_deployment":{"id":"ab02"},"latest_deployment":{"id":"ab02","created_on":"2026-12-02T00:00:00Z"}}`)
		case p == "/accounts/acc1/pages/projects/site/deployments":
			ok(`[{"id":"ab01","environment":"production","created_on":"2026-12-01T00:00:00Z"},{"id":"ab02","environment":"production","created_on":"2026-12-02T00:00:00Z"}]`)
		case p == "/accounts/acc1/pages/projects/site/deployments/ab01":
			ok(`{"id":"ab01","environment":"production","created_on":"2026-12-01T00:00:00Z"}`)
		case p == "/accounts/acc1/pages/projects/site/deployments/ab02":
			ok(`{"id":"ab02","environment":"production","created_on":"2026-12-02T00:00:00Z"}`)
		case p == "/accounts/acc1/pages/projects/site/deployments/ac01":
			ok(`{"id":"ac01","environment":"preview","created_on":"2026-12-03T00:00:00Z"}`)
		case strings.HasSuffix(p, "/rollback"):
			ok(`{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":7003,"message":"not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func TestCloudflareWorkersListAndDeployments(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Workers []struct {
			Name   string `json:"name"`
			Routes []struct {
				Pattern string `json:"pattern"`
			} `json:"routes"`
			CustomDomains []struct {
				Hostname string `json:"hostname"`
			} `json:"custom_domains"`
			Latest *struct {
				ID string `json:"id"`
			} `json:"latest"`
		} `json:"workers"`
		Pages []struct {
			Name   string `json:"name"`
			Latest *struct {
				Env string `json:"env"`
			} `json:"latest"`
		} `json:"pages"`
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Workers) != 1 || len(out.Pages) != 1 {
		t.Fatalf("decode %v: %s", err, rec.Body)
	}
	w := out.Workers[0]
	if len(w.Routes) != 1 || len(w.CustomDomains) != 1 || w.Latest == nil || w.Latest.ID != "ad02" || out.Pages[0].Latest.Env != "production" || out.Sources["cloudflare"] != "ok" {
		t.Fatalf("unexpected list: %s", rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers/api/deployments", "")
	if rec.Code != http.StatusOK || strings.Index(rec.Body.String(), "ad02") > strings.Index(rec.Body.String(), "ad01") || !strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("worker deployments = %d %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/pages/site/deployments?env=production", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"ab02"`) || strings.Count(rec.Body.String(), `"active":true`) != 1 {
		t.Fatalf("pages deployments = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/pages/site/deployments?env=bogus", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad env = %d", rec.Code)
	}
}

func TestCloudflareWorkersListNotConnectedIsEmptyArrays(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"workers":[]`) || !strings.Contains(rec.Body.String(), `"pages":[]`) || !strings.Contains(rec.Body.String(), "not_connected") {
		t.Fatalf("not connected = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareWorkersRollbackPlanStepUpAndAlreadyActive(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/cloudflare/workers/api/rollback"
	rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ad01","dry_run":true}`)
	var plan struct {
		Critical bool `json:"critical"`
		StepUp   struct {
			Required bool `json:"required"`
		} `json:"step_up"`
		Plan struct {
			Rollback struct {
				Target string `json:"target"`
				From   struct{ ID string }
				To     struct{ ID string }
			} `json:"rollback"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK || !plan.Critical || !plan.StepUp.Required ||
		plan.Plan.Rollback.Target != "api" || plan.Plan.Rollback.From.ID != "ad02" || plan.Plan.Rollback.To.ID != "ad01" {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ad02"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already_active") {
		t.Fatalf("already active = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ee"}`); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "deployment_not_found") {
		t.Fatalf("unknown = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ad01"}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
		t.Fatalf("no step-up = %d %s", rec.Code, rec.Body)
	}
	if len(posts) != 0 {
		t.Fatalf("a refused rollback reached Cloudflare: %v", posts)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.workers.rollback"); n != 0 {
		t.Fatalf("refused rollback wrote %d audit rows", n)
	}
}

func TestCloudflareWorkersRollbackFailureWritesAudit(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/workers/api/rollback", `{"deployment_id":"ad01"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed rollback = %d %s", rec.Code, rec.Body)
	}
	n, detail := r2AuditCount(t, db, "cloudflare.workers.rollback")
	if n != 1 || !strings.Contains(detail, "failed") {
		t.Fatalf("failed rollback audit rows = %d %s", n, detail)
	}
	if len(posts) != 1 {
		t.Fatalf("posts = %v", posts)
	}
}

func TestCloudflarePagesRollback(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	const path = "/api/v1/cloudflare/pages/site/rollback"
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ab02"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already_active") {
		t.Fatalf("already active = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ff"}`); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "deployment_not_found") {
		t.Fatalf("unknown = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ac01"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not_production") {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ab01","dry_run":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"critical":true`) || !strings.Contains(rec.Body.String(), `"to":{"id":"ab01"`) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"deployment_id":"ab01"}`); rec.Code != http.StatusOK {
		t.Fatalf("rollback = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.pages.rollback"); n != 1 || len(posts) != 1 {
		t.Fatalf("audit rows %d posts %v", n, posts)
	}
}

func TestCloudflareWorkersViewOnlyAndDeny(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_w", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:workers",
		Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const plain = "workers-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_w", Name: "t", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, plain))
		return rec.Code
	}
	if code := call(http.MethodGet, "/api/v1/cloudflare/workers", ""); code != http.StatusOK {
		t.Fatalf("view-only list = %d", code)
	}
	for _, p := range []string{"/api/v1/cloudflare/workers/api/rollback", "/api/v1/cloudflare/pages/site/rollback"} {
		if code := call(http.MethodPost, p, `{"deployment_id":"ad01","dry_run":true}`); code != http.StatusForbidden {
			t.Fatalf("view-only rollback on %s = %d, want 403", p, code)
		}
	}
	if err := db.UpdateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_w", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:workers",
		Actions: []string{store.CloudflareActionView, store.CloudflareActionWorkersWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if code := call(http.MethodPost, "/api/v1/cloudflare/workers/api/rollback", `{"deployment_id":"ad01","dry_run":true}`); code != http.StatusOK {
		t.Fatalf("rollback with the write grant = %d", code)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_w_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account/area:workers"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_w_deny", "pol_w_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if code := call(http.MethodPost, "/api/v1/cloudflare/workers/api/rollback", `{"deployment_id":"ad01","dry_run":true}`); code != http.StatusForbidden {
		t.Fatalf("rollback under a Deny = %d, want 403", code)
	}
}

// countingProxy forwards to the current Cloudflare fake and counts upstream calls to one path suffix.
func countingProxy(t *testing.T, suffix string, delay time.Duration) *atomic.Int32 {
	t.Helper()
	target, err := url.Parse(cloudflareConsoleBase)
	if err != nil {
		t.Fatal(err)
	}
	var n atomic.Int32
	rp := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, suffix) {
			n.Add(1)
			time.Sleep(delay)
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	return &n
}

func TestCloudflareWorkersListCachesAndMergesReads(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	scripts := countingProxy(t, "/workers/scripts", 150*time.Millisecond)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers", "").Code
		}()
	}
	wg.Wait()
	for _, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("concurrent list codes = %v", codes)
		}
	}
	if rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers", ""); rec.Code != http.StatusOK {
		t.Fatalf("cached list = %d", rec.Code)
	}
	if n := scripts.Load(); n != 1 {
		t.Fatalf("upstream script lists = %d, want 1 for concurrent and cached reads", n)
	}
}

func TestCloudflareWorkersListSourcesAreSeparate(t *testing.T) {
	var posts []string
	workersFake(t, &posts)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers", "")
	if !strings.Contains(rec.Body.String(), `"workers":"ok"`) || !strings.Contains(rec.Body.String(), `"pages":"ok"`) || !strings.Contains(rec.Body.String(), `"cloudflare":"ok"`) {
		t.Fatalf("sources = %s", rec.Body)
	}
}

func TestCloudflareWorkersRejectedTokenAndBadIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":10000,"message":"auth"}]}`)
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers/api/deployments", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "rejected the token") {
		t.Fatalf("401 upstream = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/workers/.hidden/deployments", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("dotted name = %d", rec.Code)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/workers/api/rollback", `{"deployment_id":"../x","dry_run":true}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "deployment_id is missing or invalid") {
		t.Fatalf("bad id = %d %s", rec.Code, rec.Body)
	}
}
