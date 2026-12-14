package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cdn"
	"github.com/glincker/levelrail/internal/store"
)

// cacheFake serves one zone named zoneName; purge bodies and graphql calls are recorded and purgeFail makes purges answer 502.
type cacheFake struct {
	mu        sync.Mutex
	purges    []string
	graphqls  int
	devPatch  []string
	purgeFail bool
}

func (f *cacheFake) install(t *testing.T, zoneName string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) { _, _ = fmt.Fprintf(w, `{"success":true,"result":%s}`, result) }
		body, _ := io.ReadAll(r.Body)
		p := r.URL.Path
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case p == "/zones/"+testZone:
			ok(`{"id":"` + testZone + `","name":"` + zoneName + `"}`)
		case p == "/zones/"+testZone+"/settings":
			ok(`[{"id":"cache_level","value":"aggressive"},{"id":"browser_cache_ttl","value":14400},{"id":"always_online","value":"on"},{"id":"development_mode","value":"on","time_remaining":600}]`)
		case strings.HasSuffix(p, "/cache/tiered_cache_smart_topology_enable"):
			ok(`{"value":"on"}`)
		case r.Method == http.MethodPatch && strings.HasSuffix(p, "/settings/development_mode"):
			f.devPatch = append(f.devPatch, string(body))
			ok(`{"id":"development_mode","value":"on"}`)
		case r.Method == http.MethodPost && strings.HasSuffix(p, "/purge_cache"):
			f.purges = append(f.purges, string(body))
			if f.purgeFail {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":1,"message":"boom"}]}`)
				return
			}
			ok(`{"id":"p1"}`)
		case p == "/graphql":
			f.graphqls++
			_, _ = fmt.Fprint(w, `{"data":{"viewer":{"zones":[{"groups":[{"dimensions":{"t":"2026-12-13T10:00:00Z"},"sum":{"requests":10,"cachedRequests":6,"bytes":1000,"cachedBytes":600,"threats":1,"responseStatusMap":[{"edgeResponseStatus":404,"requests":2},{"edgeResponseStatus":502,"requests":1},{"edgeResponseStatus":200,"requests":7}]}}]}]}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":7003,"message":"not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func (f *cacheFake) purgeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.purges)
}

const cacheBase = "/api/v1/cloudflare/zones/" + testZone

func cacheSetup(t *testing.T, zone string) (*cacheFake, *Router, *http.Cookie, *store.DB) {
	t.Helper()
	f := &cacheFake{}
	f.install(t, zone)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	return f, rt, loginTestSession(t, rt, db), db
}

func grantStepUp(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
}

func TestCloudflareCacheStatusAndBadZone(t *testing.T) {
	_, rt, cookie, _ := cacheSetup(t, "status.example.com")
	rec := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/cache", "")
	var out struct {
		CacheLevel string `json:"cache_level"`
		Dev        struct {
			On        bool    `json:"on"`
			ExpiresAt *string `json:"expires_at"`
		} `json:"development_mode"`
		Tiered bool              `json:"tiered_cache"`
		Recent []json.RawMessage `json:"recent_purges"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.CacheLevel != "aggressive" || !out.Dev.On || out.Dev.ExpiresAt == nil || !out.Tiered || out.Recent == nil {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/zones/NOPE/cache", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad zone = %d", rec.Code)
	}
}

func TestCloudflarePurgeValidation(t *testing.T) {
	f, rt, cookie, _ := cacheSetup(t, "valid.example.com")
	path := cacheBase + "/cache/purge"
	cases := map[string]struct {
		body, code string
	}{
		"none":     {`{}`, "invalid_purge"},
		"two":      {`{"tags":["a"],"hosts":["valid.example.com"]}`, "invalid_purge"},
		"outside":  {`{"urls":["https://other.test/x"],"dry_run":true}`, "url_outside_zone"},
		"suffix":   {`{"urls":["https://evilvalid.example.com/x"],"dry_run":true}`, "url_outside_zone"},
		"prefix":   {`{"prefixes":["other.test/a/"],"dry_run":true}`, "url_outside_zone"},
		"badscope": {`{"urls":["ftp://valid.example.com/x"],"dry_run":true}`, "invalid_purge"},
	}
	for name, c := range cases {
		rec := doPolicy(t, rt, cookie, http.MethodPost, path, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.code) {
			t.Fatalf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.purgeCount() != 0 {
		t.Fatal("a refused purge reached Cloudflare")
	}
}

func TestCloudflarePurgeDryRunNeverCallsPurgeAndSubdomainsPass(t *testing.T) {
	f, rt, cookie, _ := cacheSetup(t, "dry.example.com")
	rec := doPolicy(t, rt, cookie, http.MethodPost, cacheBase+"/cache/purge", `{"urls":["https://a.dry.example.com/x","https://dry.example.com/y"],"dry_run":true}`)
	var out struct {
		Critical bool `json:"critical"`
		StepUp   struct {
			Required bool `json:"required"`
		} `json:"step_up"`
		Plan struct {
			Purge struct {
				Kind    string   `json:"kind"`
				Count   int      `json:"count"`
				Sample  []string `json:"sample"`
				Batches int      `json:"batches"`
			} `json:"purge"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Critical || out.StepUp.Required || out.Plan.Purge.Kind != "urls" || out.Plan.Purge.Count != 2 || len(out.Plan.Purge.Sample) != 2 || out.Plan.Purge.Batches != 1 {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, cacheBase+"/cache/purge", `{"everything":true,"dry_run":true}`)
	if !strings.Contains(rec.Body.String(), `"critical":true`) || !strings.Contains(rec.Body.String(), `"required":true`) {
		t.Fatalf("everything dry run = %s", rec.Body)
	}
	if f.purgeCount() != 0 {
		t.Fatal("a dry run called the purge endpoint")
	}
}

func TestCloudflarePurgeEverythingAndBulkNeedStepUp(t *testing.T) {
	f, rt, cookie, db := cacheSetup(t, "stepup.example.com")
	path := cacheBase + "/cache/purge"
	var urls []string
	for i := range 26 {
		urls = append(urls, fmt.Sprintf(`"https://stepup.example.com/%d"`, i))
	}
	for name, body := range map[string]string{"everything": `{"everything":true}`, "bulk": `{"urls":[` + strings.Join(urls, ",") + `]}`} {
		if rec := doPolicy(t, rt, cookie, http.MethodPost, path, body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
			t.Fatalf("%s without step-up = %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.purgeCount() != 0 {
		t.Fatal("a refused purge reached Cloudflare")
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.cache.purge"); n != 0 {
		t.Fatalf("refused purge wrote %d audit rows", n)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"tags":["a","b"]}`); rec.Code != http.StatusOK {
		t.Fatalf("small tag purge needs no step-up, got %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflarePurgeGoesThroughCDNHistoryAndBatches(t *testing.T) {
	f, rt, cookie, db := cacheSetup(t, "history.example.com")
	grantStepUp(t, rt, cookie)
	var urls []string
	for i := range 31 {
		urls = append(urls, fmt.Sprintf(`"https://history.example.com/%d"`, i))
	}
	rec := doPolicy(t, rt, cookie, http.MethodPost, cacheBase+"/cache/purge", `{"urls":[`+strings.Join(urls, ",")+`]}`)
	if rec.Code != http.StatusOK || f.purgeCount() != 2 {
		t.Fatalf("purge = %d %s, upstream calls %d", rec.Code, rec.Body, f.purgeCount())
	}
	recs := cdn.DefaultHistory().List(cdn.ZoneKey("history.example.com"), 0)
	if len(recs) != 1 || recs[0].Source != cdn.SourceHub || recs[0].Kind != cdn.KindURLs || recs[0].Count != 31 || !recs[0].OK {
		t.Fatalf("history = %+v", recs)
	}
	status := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/cache", "")
	if !strings.Contains(status.Body.String(), `"source":"hub"`) || !strings.Contains(status.Body.String(), `"count":31`) {
		t.Fatalf("status purges = %s", status.Body)
	}
	if n, detail := r2AuditCount(t, db, "cloudflare.cache.purge"); n != 1 || strings.Contains(detail, "failed") {
		t.Fatalf("audit rows %d %s", n, detail)
	}
}

func TestCloudflarePurgeFailureWritesAuditAndHistory(t *testing.T) {
	f, rt, cookie, db := cacheSetup(t, "fail.example.com")
	f.purgeFail = true
	rec := doPolicy(t, rt, cookie, http.MethodPost, cacheBase+"/cache/purge", `{"hosts":["a.fail.example.com"]}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed purge = %d %s", rec.Code, rec.Body)
	}
	if n, detail := r2AuditCount(t, db, "cloudflare.cache.purge"); n != 1 || !strings.Contains(detail, "failed") {
		t.Fatalf("failed purge audit rows = %d %s", n, detail)
	}
	if recs := cdn.DefaultHistory().List(cdn.ZoneKey("fail.example.com"), 0); len(recs) != 1 || recs[0].OK {
		t.Fatalf("history = %+v", recs)
	}
}

func TestCloudflareDevModeDryRunAndSet(t *testing.T) {
	f, rt, cookie, db := cacheSetup(t, "dev.example.com")
	path := cacheBase + "/cache/development-mode"
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"on":true,"dry_run":true}`); rec.Code != http.StatusOK || len(f.devPatch) != 0 {
		t.Fatalf("dry run = %d %s patches %v", rec.Code, rec.Body, f.devPatch)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing on = %d", rec.Code)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"on":true}`); rec.Code != http.StatusOK || len(f.devPatch) != 1 {
		t.Fatalf("set = %d %s", rec.Code, rec.Body)
	}
	if n, _ := r2AuditCount(t, db, "cloudflare.cache.dev_mode.set"); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
}

func TestCloudflareAnalyticsRangeAndCache(t *testing.T) {
	f, rt, cookie, _ := cacheSetup(t, "stats.example.com")
	for _, q := range []string{"since=2026-12-10&until=2026-12-09", "since=2026-10-01&until=2026-12-09", "since=x", "step=week", "since=2026-12-01&until=2026-12-08&step=hour"} {
		if rec := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/analytics?"+q, ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_range") {
			t.Fatalf("%s = %d %s", q, rec.Code, rec.Body)
		}
	}
	const q = "?since=2026-12-13T00:00:00Z&until=2026-12-14T00:00:00Z"
	rec := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/analytics"+q, "")
	var out struct {
		Totals struct {
			Requests  int64 `json:"requests"`
			Status4xx int64 `json:"status_4xx"`
			Status5xx int64 `json:"status_5xx"`
		} `json:"totals"`
		Range struct{ Step string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Totals.Requests != 10 || out.Totals.Status4xx != 2 || out.Totals.Status5xx != 1 || !strings.Contains(rec.Body.String(), `"step":"hour"`) {
		t.Fatalf("analytics = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/analytics"+q, ""); rec.Code != http.StatusOK {
		t.Fatalf("cached = %d", rec.Code)
	}
	if f.graphqls != 1 {
		t.Fatalf("graphql calls = %d, want 1 for a cached range", f.graphqls)
	}
}

func TestCloudflareCacheViewOnlyAndDeny(t *testing.T) {
	_, rt, _, db := cacheSetup(t, "authz.example.com")
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	grant := store.CloudflareGrant{ID: "cfg_c", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "zone:" + testZone, Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}
	if err := db.CreateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	const plain = "cache-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_c", Name: "t", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, plain))
		return rec.Code
	}
	cdn.DefaultHistory().Add(cdn.ZoneKey("authz.example.com"), cdn.PurgeRecord{At: time.Now().UTC(), By: "alice", Kind: cdn.KindTags, Count: 1, Source: cdn.SourceHub, OK: true})
	body := func() string {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, cacheBase+"/cache", "", plain))
		return rec.Body.String()
	}
	if b := body(); !strings.Contains(b, `"by":""`) || strings.Contains(b, "alice") {
		t.Fatalf("view-only caller must not see actors: %s", b)
	}
	if code := call(http.MethodGet, cacheBase+"/cache", ""); code != http.StatusOK {
		t.Fatalf("view-only status = %d", code)
	}
	if code := call(http.MethodPost, cacheBase+"/cache/purge", `{"tags":["a"],"dry_run":true}`); code != http.StatusForbidden {
		t.Fatalf("view-only purge = %d, want 403", code)
	}
	grant.Actions = []string{store.CloudflareActionView, store.CloudflareActionEdgeWrite}
	if err := db.UpdateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	if code := call(http.MethodPost, cacheBase+"/cache/purge", `{"tags":["a"],"dry_run":true}`); code != http.StatusOK {
		t.Fatalf("purge with the write grant = %d", code)
	}
	if b := body(); !strings.Contains(b, `"by":"alice"`) {
		t.Fatalf("edit.write caller should see actors: %s", b)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_c_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account/zone:` + testZone + `"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_c_deny", "pol_c_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if code := call(http.MethodPost, cacheBase+"/cache/purge", `{"tags":["a"],"dry_run":true}`); code != http.StatusForbidden {
		t.Fatalf("purge under a Deny = %d, want 403", code)
	}
}

func TestCloudflarePurgeHostsAndPrefixesStepUp(t *testing.T) {
	f, rt, cookie, _ := cacheSetup(t, "hosts.example.com")
	path := cacheBase + "/cache/purge"
	for name, body := range map[string]string{
		"apex host":   `{"hosts":["hosts.example.com"]}`,
		"apex prefix": `{"prefixes":["hosts.example.com/"]}`,
		"bare prefix": `{"prefixes":["hosts.example.com"]}`,
	} {
		if rec := doPolicy(t, rt, cookie, http.MethodPost, path, body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up") {
			t.Fatalf("%s without step-up = %d %s", name, rec.Code, rec.Body)
		}
	}
	var hosts []string
	for i := range 26 {
		hosts = append(hosts, fmt.Sprintf(`"h%d.hosts.example.com"`, i))
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"hosts":[`+strings.Join(hosts, ",")+`]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("bulk hosts without step-up = %d", rec.Code)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, path, `{"prefixes":["a.hosts.example.com/docs/"]}`); rec.Code != http.StatusOK {
		t.Fatalf("scoped prefix = %d %s", rec.Code, rec.Body)
	}
	if f.purgeCount() != 1 {
		t.Fatalf("upstream purges = %d, want only the scoped prefix", f.purgeCount())
	}
}

func TestCloudflareAnalyticsRoundsToBucketsAndSharesCache(t *testing.T) {
	f, rt, cookie, _ := cacheSetup(t, "round.example.com")
	a := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/analytics?since=2026-12-13T00:10:00Z&until=2026-12-13T05:20:00Z", "")
	b := doPolicy(t, rt, cookie, http.MethodGet, cacheBase+"/analytics?since=2026-12-13T00:50:00Z&until=2026-12-13T05:40:00Z", "")
	for _, rec := range []*httptest.ResponseRecorder{a, b} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"since":"2026-12-13T00:00:00Z","until":"2026-12-13T06:00:00Z"`) {
			t.Fatalf("range not rounded = %d %s", rec.Code, rec.Body)
		}
	}
	if f.graphqls != 1 {
		t.Fatalf("graphql calls = %d, want 1 for ranges in the same buckets", f.graphqls)
	}
}
