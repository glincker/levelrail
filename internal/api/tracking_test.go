package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/integrations"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// fakeErrorServer is a GlitchTip with one organization, one team and the project "existing".
type fakeErrorServer struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []string
	refuse  bool
	down    bool
	dsn     string
	firstAt time.Time
}

func newFakeErrorServer(t *testing.T) *fakeErrorServer {
	t.Helper()
	f := &fakeErrorServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		dsn := strings.Replace(f.URL, "http://", "http://pub@", 1) + "/1"
		if f.dsn != "" {
			dsn = f.dsn
		}
		if f.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/envelope/") {
			return
		}
		if f.refuse || r.Header.Get("Authorization") != "Bearer good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch path := strings.TrimPrefix(r.URL.Path, "/api/0/"); {
		case path == "organizations/":
			_, _ = io.WriteString(w, `[{"slug":"acme"}]`)
		case path == "organizations/acme/projects/":
			_, _ = io.WriteString(w, `[{"id":"9","slug":"existing","name":"existing"}]`)
		case path == "organizations/acme/teams/":
			_, _ = io.WriteString(w, `[{"slug":"ops"}]`)
		case path == "teams/acme/ops/projects/":
			_, _ = io.WriteString(w, `{"id":"1","slug":"web","name":"web"}`)
		case strings.HasSuffix(path, "/keys/"):
			_, _ = io.WriteString(w, `[{"dsn":{"public":"`+dsn+`"}}]`)
		case strings.HasSuffix(path, "/issues/"):
			_ = json.NewEncoder(w).Encode([]map[string]string{{"title": "boom", "firstSeen": f.firstAt.Format(time.RFC3339)}})
		case path == "projects/acme/web/":
			_, _ = io.WriteString(w, `{"id":"1","slug":"web","name":"web"}`)
		case path == "projects/acme/existing/":
			_, _ = io.WriteString(w, `{"id":"9","slug":"existing","name":"existing"}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeErrorServer) count(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == call {
			n++
		}
	}
	return n
}

type trackingHarness struct {
	rt     *Router
	db     *store.DB
	keys   *secrets.Manager
	server *fakeErrorServer
	root   string
	member string
}

func newTrackingHarness(t *testing.T) *trackingHarness {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	h := &trackingHarness{db: db, keys: secrets.NewManager(db, mk), server: newFakeErrorServer(t)}
	h.rt = NewRouter(discardLogger(), testBrand(), db, WithSecretSetter(h.keys))
	h.root = seedMatrixToken(t, db, "trk-root", []string{AbilityRoot})
	h.member = seedMatrixToken(t, db, "trk-member", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	seedAppIntegrationApp(t, db, "web")
	h.allowPrivate(t)
	return h
}

func (h *trackingHarness) allowPrivate(t *testing.T) {
	t.Helper()
	if _, err := h.rt.runtimeSettings.Set(t.Context(), runtimesettings.KeyTrackingAllowPrivate, json.RawMessage(`true`), "test"); err != nil {
		t.Fatal(err)
	}
}

func (h *trackingHarness) do(t *testing.T, token, method, path, body string, want int, out any) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Body.String()
}

func (h *trackingHarness) connect(t *testing.T, name string, shared bool) string {
	t.Helper()
	var c trackingConnectionResource
	body, _ := json.Marshal(map[string]any{"name": name, "provider": "glitchtip", "base_url": h.server.URL, "api_key": "good-key", "shared": shared})
	raw := h.do(t, h.root, http.MethodPost, "/api/v1/tracking/connections", string(body), http.StatusCreated, &c)
	if strings.Contains(raw, "good-key") {
		t.Fatal("the API key was sent back")
	}
	return c.ID
}

func TestTrackingConnectChecksTheKeyBeforeStoring(t *testing.T) {
	h := newTrackingHarness(t)
	const path = "/api/v1/tracking/connections"
	h.do(t, h.root, http.MethodPost, path, `{"provider":"glitchtip","base_url":"`+h.server.URL+`","api_key":"wrong"}`, http.StatusUnprocessableEntity, nil)
	h.do(t, h.root, http.MethodPost, path, `{"provider":"nope","api_key":"x"}`, http.StatusBadRequest, nil)
	h.do(t, h.root, http.MethodPost, path, `{"provider":"glitchtip"}`, http.StatusBadRequest, nil)
	h.do(t, h.member, http.MethodPost, path, `{"provider":"glitchtip","api_key":"good-key"}`, http.StatusForbidden, nil)
	if _, err := h.rt.runtimeSettings.Set(t.Context(), runtimesettings.KeyTrackingAllowPrivate, json.RawMessage(`false`), "test"); err != nil {
		t.Fatal(err)
	}
	h.do(t, h.root, http.MethodPost, path, `{"provider":"glitchtip","base_url":"https://127.0.0.1:1","api_key":"good-key"}`, http.StatusUnprocessableEntity, nil)
	if list, _ := h.db.ListTrackingConnections(t.Context()); len(list) != 0 {
		t.Fatalf("a refused connection was stored: %+v", list)
	}
}

func TestTrackingAttachRights(t *testing.T) {
	h := newTrackingHarness(t)
	private, shared := h.connect(t, "private", false), h.connect(t, "shared", true)
	const path = "/api/v1/apps/web/tracking"

	var seen appTrackingResponse
	h.do(t, h.member, http.MethodGet, path, "", http.StatusOK, &seen)
	if len(seen.Connections) != 1 || seen.Connections[0].ID != shared || seen.CanManage {
		t.Fatalf("member sees %+v, want only the shared connection", seen)
	}
	h.do(t, h.member, http.MethodPost, path, `{"connection_id":"`+private+`"}`, http.StatusNotFound, nil)
	h.do(t, h.member, http.MethodPost, path, `{"connection_id":"`+shared+`","project":"existing"}`, http.StatusForbidden, nil)
	reader := seedMatrixToken(t, h.db, "trk-reader", []string{AbilityRead})
	h.do(t, reader, http.MethodPost, path, `{"connection_id":"`+shared+`"}`, http.StatusForbidden, nil)

	var link appTrackingLinkResource
	raw := h.do(t, h.member, http.MethodPost, path, `{"connection_id":"`+shared+`"}`, http.StatusCreated, &link)
	if strings.Contains(raw, "pub@") || link.ProjectName != "web" {
		t.Fatalf("attach answer = %s", raw)
	}
	dsn, err := h.keys.Resolve(t.Context(), store.AppIntegrationSecretsKey("web", "glitchtip"), "SENTRY_DSN")
	if err != nil || !strings.Contains(dsn, "pub@") {
		t.Fatalf("SENTRY_DSN = %q, %v", dsn, err)
	}
	// A second server would set the same variable, so it is refused before a project is made there.
	before := h.server.count("POST /api/0/teams/acme/ops/projects/")
	h.do(t, h.root, http.MethodPost, path, `{"connection_id":"`+private+`"}`, http.StatusConflict, nil)
	if after := h.server.count("POST /api/0/teams/acme/ops/projects/"); after != before {
		t.Error("a refused attach created a project")
	}

	h.do(t, h.root, http.MethodDelete, "/api/v1/tracking/connections/"+shared, "", http.StatusConflict, nil)
	if _, err := h.keys.Resolve(t.Context(), store.TrackingConnectionSecretsKey(shared), trackingSecretAPIKey); err != nil {
		t.Errorf("a refused disconnect destroyed the key: %v", err)
	}
	seedAppIntegrationApp(t, h.db, "other")
	h.do(t, h.member, http.MethodDelete, "/api/v1/apps/other/tracking/"+link.ID, "", http.StatusNotFound, nil)
	h.do(t, h.member, http.MethodDelete, path+"/"+link.ID, "", http.StatusNoContent, nil)
	if ok, _ := h.keys.Exists(t.Context(), store.AppIntegrationSecretsKey("web", "glitchtip"), "SENTRY_DSN"); ok {
		t.Error("detach left the DSN behind")
	}
	h.do(t, h.root, http.MethodDelete, "/api/v1/tracking/connections/"+shared, "", http.StatusNoContent, nil)
	if ok, _ := h.keys.Exists(t.Context(), store.TrackingConnectionSecretsKey(shared), trackingSecretAPIKey); ok {
		t.Error("disconnect left the key behind")
	}
}

func TestTrackingSyncReportsDeploysOnce(t *testing.T) {
	h := newTrackingHarness(t)
	ctx := t.Context()
	id := h.connect(t, "errors", false)
	h.do(t, h.root, http.MethodPost, "/api/v1/apps/web/tracking", `{"connection_id":"`+id+`","project":"existing"}`, http.StatusCreated, nil)
	done := time.Now().UTC().Add(time.Second)
	if err := h.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d1", ServiceName: "web", Image: "web:2", CommitSHA: "abc", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: done}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.FinishDeployAttempt(ctx, "d1", store.DeployAttemptStatusSucceeded, done, ""); err != nil {
		t.Fatal(err)
	}
	h.server.firstAt = done.Add(time.Minute)

	status := func() trackingReleaseResource {
		t.Helper()
		var res appTrackingResponse
		h.do(t, h.root, http.MethodGet, "/api/v1/apps/web/tracking?deploy=d1", "", http.StatusOK, &res)
		if len(res.Links) != 1 || len(res.Links[0].Releases) != 1 {
			t.Fatalf("tracking = %+v", res)
		}
		return res.Links[0].Releases[0]
	}

	h.server.refuse = true
	h.rt.runTrackingSync(ctx, done.Add(2*time.Minute))
	if got := status(); got.Status != store.TrackingReleaseFailed || got.Error == "" || got.NewErrors != nil {
		t.Fatalf("while refused = %+v, want failed with an unknown error count", got)
	}
	h.server.refuse = false
	h.rt.runTrackingSync(ctx, done.Add(3*time.Minute))
	h.rt.runTrackingSync(ctx, done.Add(4*time.Minute))
	if got := status(); got.Status != store.TrackingReleaseSent || got.NewErrors == nil || *got.NewErrors != 1 {
		t.Fatalf("after recovery = %+v, want sent with one new error", got)
	}
	if n := h.server.count("POST /api/0/organizations/acme/releases/abc/deploys/"); n != 1 {
		t.Errorf("deploy reported %d times, want once", n)
	}
	if n := h.server.count("POST /api/1/envelope/"); n != 1 {
		t.Errorf("test event sent %d times, want once", n)
	}
}

const fakeCreateProject = "POST /api/0/teams/acme/ops/projects/"

func TestTrackingAttachRefusesValuesTheServerMayNotSet(t *testing.T) {
	h := newTrackingHarness(t)
	id := h.connect(t, "errors", true)
	for _, dsn := range []string{"op://vault/item/field", " doppler://app/prd/KEY", "awssm://prod/db", "ftp://pub@x/1", "https://pub@x/${SECRET}", "not a url"} {
		h.server.dsn = dsn
		h.do(t, h.member, http.MethodPost, "/api/v1/apps/web/tracking", `{"connection_id":"`+id+`"}`, http.StatusBadGateway, nil)
	}
	if ok, _ := h.keys.Exists(t.Context(), store.AppIntegrationSecretsKey("web", "glitchtip"), "SENTRY_DSN"); ok {
		t.Fatal("a refused value was stored")
	}
	// Every retry used the project the first one made.
	h.server.dsn = ""
	h.do(t, h.member, http.MethodPost, "/api/v1/apps/web/tracking", `{"connection_id":"`+id+`"}`, http.StatusCreated, nil)
	if n := h.server.count(fakeCreateProject); n != 1 {
		t.Errorf("created %d projects, want 1", n)
	}

	posthog, _ := integrations.Get("posthog")
	for key, bad := range map[string]bool{"phc_Ab-12": false, "infisical://x/y": true, "a b": true, "${X}": true} {
		env := map[string]string{"NEXT_PUBLIC_POSTHOG_KEY": key, "NEXT_PUBLIC_POSTHOG_HOST": "https://us.i.posthog.com"}
		if got := h.rt.badTrackingEnv(t.Context(), posthog, env); (got != "") != bad {
			t.Errorf("key %q refused = %q, want %t", key, got, bad)
		}
	}
}

func TestTrackingProjectCreateCooldown(t *testing.T) {
	h := newTrackingHarness(t)
	id := h.connect(t, "errors", true)
	body := `{"connection_id":"` + id + `"}`
	h.server.down = true
	h.do(t, h.member, http.MethodPost, "/api/v1/apps/web/tracking", body, http.StatusBadGateway, nil)
	h.server.down = false
	h.do(t, h.member, http.MethodPost, "/api/v1/apps/web/tracking", body, http.StatusTooManyRequests, nil)
	if n := h.server.count(fakeCreateProject); n != 0 {
		t.Errorf("created %d projects during the cooldown", n)
	}
	seedAppIntegrationApp(t, h.db, "other")
	h.do(t, h.member, http.MethodPost, "/api/v1/apps/other/tracking", body, http.StatusCreated, nil)
}

func TestTrackingSyncOutageSpendsNoTries(t *testing.T) {
	h := newTrackingHarness(t)
	ctx := t.Context()
	id := h.connect(t, "errors", false)
	h.do(t, h.root, http.MethodPost, "/api/v1/apps/web/tracking", `{"connection_id":"`+id+`","project":"existing"}`, http.StatusCreated, nil)
	links, err := h.db.ListTrackingLinks(ctx)
	if err != nil || len(links) != 1 {
		t.Fatalf("links = %+v, %v", links, err)
	}
	done := time.Now().UTC().Add(time.Second)
	for i, d := range []string{"d1", "d2", "d3"} {
		at := done.Add(time.Duration(i) * time.Second)
		if err := h.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: d, ServiceName: "web", Image: "web:2", CommitSHA: "sha-" + d, Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := h.db.FinishDeployAttempt(ctx, d, store.DeployAttemptStatusSucceeded, at, ""); err != nil {
			t.Fatal(err)
		}
	}
	const mark, issues = "POST /api/0/organizations/acme/releases/", "GET /api/0/organizations/acme/issues/"
	h.server.down = true
	now := done.Add(time.Minute)
	h.rt.runTrackingSync(ctx, now)
	h.rt.runTrackingSync(ctx, now.Add(5*time.Second))
	if n, m := h.server.count(mark), h.server.count(issues); n != 1 || m != 0 {
		t.Fatalf("calls to a server that is down = %d marks, %d reads, want 1 and 0", n, m)
	}
	releases, err := h.db.ListTrackingReleases(ctx, links[0].ID, "", 10)
	if err != nil || len(releases) != 1 || releases[0].Status != store.TrackingReleaseFailed || releases[0].Attempts != 0 {
		t.Fatalf("releases = %+v, %v, want one failed with no try spent", releases, err)
	}
	h.server.down = false
	h.rt.runTrackingSync(ctx, now.Add(10*time.Minute))
	releases, _ = h.db.ListTrackingReleases(ctx, links[0].ID, "", 10)
	if len(releases) != 3 {
		t.Fatalf("after the outage = %+v, want all three", releases)
	}
	for _, r := range releases {
		if r.Status != store.TrackingReleaseSent {
			t.Errorf("%s = %s, want sent", r.DeployID, r.Status)
		}
	}
	if c, err := h.db.GetTrackingConnection(ctx, id); err != nil || c.Outages != 0 || !c.RetryAt.IsZero() {
		t.Errorf("connection = %+v, %v, want the outage cleared", c, err)
	}
}

func TestTrackingSyncSweepsKeysWithoutAConnection(t *testing.T) {
	h := newTrackingHarness(t)
	ctx := t.Context()
	live := store.TrackingConnectionSecretsKey(h.connect(t, "errors", false))
	gone := store.TrackingConnectionSecretsKey("trk_gone")
	if err := h.keys.SetValueGuarded(ctx, gone, trackingSecretAPIKey, "left-behind", true); err != nil {
		t.Fatal(err)
	}
	// No app is linked, so the leftover key alone has to start the loop.
	if work, err := h.db.TrackingWork(ctx); err != nil || len(work) != 1 || work[0] != gone {
		t.Fatalf("work = %v, %v", work, err)
	}
	h.rt.runTrackingSync(ctx, time.Now())
	if ok, _ := h.keys.Exists(ctx, gone, trackingSecretAPIKey); ok {
		t.Error("the orphaned key survived")
	}
	if ok, _ := h.keys.Exists(ctx, live, trackingSecretAPIKey); !ok {
		t.Error("the sweep destroyed a key in use")
	}
}
