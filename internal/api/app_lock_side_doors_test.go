package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// lockNotes lists the titles of the notes the lock left on an app's timeline.
func lockNotes(t *testing.T, db *store.DB, app string) []string {
	t.Helper()
	events, err := db.ListAppEvents(context.Background(), app, nil, time.Time{}, []string{store.AppEventConfigChange}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		out = append(out, e.Title)
	}
	return out
}

// The rerender has no request of its own to refuse, so the lock is read again for every member.
func TestDomainEditSkipsLockedMember(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lock           func(*testing.T, *Router, *store.DB)
		want           string
		skipped, notes int
	}{
		"protected":       {func(t *testing.T, _ *Router, db *store.DB) { protectForTest(t, db, "app-n8n") }, "localhost", 1, 1},
		"lock unreadable": {func(_ *testing.T, rt *Router, db *store.DB) { rt.apps = unreadableLockStore{db} }, "localhost", 1, 1},
		"open":            {func(*testing.T, *Router, *store.DB) {}, "n8n.example.com", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db, _ := domainEditFixture(t)
			ctx := context.Background()
			if _, _, err := db.EditServiceDomains(ctx, "app-n8n", func([]string) ([]string, error) { return []string{"n8n.example.com"}, nil }); err != nil {
				t.Fatal(err)
			}
			tok := seedMatrixToken(t, db, "root-tok", []string{AbilityRoot})
			r := httptest.NewRequest(http.MethodPatch, "/api/v1/apps/app-n8n/domains", nil)
			bearer(tok)(r)
			tc.lock(t, rt, db)
			if got := rt.rerenderDomainEnv(r, "app-n8n", nil); len(got.Skipped)+got.SkippedHidden != tc.skipped {
				t.Errorf("report = %+v, want %d skipped", got, tc.skipped)
			}
			if svc, err := db.GetDesiredService(ctx, "app-n8n"); err != nil || svc.Env["HOST"] != tc.want {
				t.Errorf("env = %+v, %v, want HOST %s", svc, err, tc.want)
			}
			if got := lockNotes(t, db, "app-n8n"); len(got) != tc.notes {
				t.Errorf("timeline = %v, want %d", got, tc.notes)
			}
		})
	}
}

func TestRotationSweepLeavesLockedApp(t *testing.T) {
	t.Parallel()
	rt, db, mgr, _ := newRotationRouter(t)
	ctx := context.Background()
	if err := db.UpsertSecretRotationPolicy(ctx, store.SecretRotationPolicy{ServiceName: "web", EnvKey: "JWT_SECRET", IntervalDays: 1, AutoRotate: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE service_secret_values SET updated_at = '2020-01-01T00:00:00.000Z' WHERE env_key = 'JWT_SECRET'`); err != nil {
		t.Fatal(err)
	}
	protectForTest(t, db, "web")
	engine := rt.rotation.Load().engine
	value := func() string {
		v, err := mgr.Resolve(ctx, "web", "JWT_SECRET")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for range 3 {
		if n := engine.Sweep(ctx); n != 0 || value() != "original-value" {
			t.Fatalf("sweep rotated %d policies of a protected app", n)
		}
	}
	if got := lockNotes(t, db, "web"); len(got) != 1 || got[0] != rotationHeldTitle {
		t.Errorf("timeline = %v, want one note for three sweeps", got)
	}
	if _, err := db.ClearAppProtection(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if n := engine.Sweep(ctx); n != 1 || value() == "original-value" {
		t.Errorf("sweep after the unprotect rotated %d, want the policy still due", n)
	}
}

func TestLockedAppKeepsItsDomains(t *testing.T) {
	t.Parallel()
	f := newGoLiveFixture(t, "203.0.113.5")
	f.setPolicy(t, `{"auto_dns":true,"www_policy":"redirect_to_apex"}`)
	ctx := context.Background()
	seedAppWithDomains(t, f.db, "example.com")
	for _, app := range []string{"old", "other"} {
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "img:v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	protectForTest(t, f.db, "web")
	protectForTest(t, f.db, "old")

	for name, call := range map[string][2]string{
		"go live":   {"/api/v1/apps/web/domains/new.example.com/go-live", f.runBody(t, "new.example.com")},
		"canonical": {"/api/v1/apps/web/domains/example.com/redirects/canonical", `{"preset":"www-to-apex"}`},
		"park":      {"/api/v1/domains/park", `{"app":"web","domain":"example.com"}`},
		"move":      {"/api/v1/domains/move", `{"domain":"example.com","from":"web","to":"other","confirm":true}`},
	} {
		if rec := f.do(t, http.MethodPost, call[0], call[1]); rec.Code != http.StatusLocked || !strings.Contains(rec.Body.String(), "apps unprotect web") {
			t.Errorf("%s = %d %s, want 423 with the unlock command", name, rec.Code, rec.Body)
		}
	}

	// The attached host still runs its checks; only the new www host is left out.
	rec := f.do(t, http.MethodPost, "/api/v1/apps/web/domains/example.com/go-live", f.runBody(t, "example.com"))
	var run goLiveResult
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("go-live of an attached host = %d %s", rec.Code, rec.Body)
	}
	for _, s := range run.Steps {
		if s.ID == stepCounterpart && (s.State != stepSkipped || !strings.Contains(s.Detail, "apps unprotect web")) {
			t.Errorf("counterpart step = %+v", s)
		}
	}
	if svc, err := f.db.GetDesiredService(ctx, "web"); err != nil || len(svc.Domains) != 1 {
		t.Errorf("domains of the protected app = %+v, %v", svc, err)
	}

	if rec := f.do(t, http.MethodPut, "/api/v1/settings/ingress", `{"apps_base_domain":"apps.example.com"}`); rec.Code != http.StatusOK {
		t.Fatalf("set base = %d %s", rec.Code, rec.Body)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/settings/ingress/apps-base-domain/backfill", `{"confirm":true}`)
	var out baseDomainBackfillResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, it := range out.Items {
		if it.App == "old" && !strings.HasPrefix(it.Status, "skipped: app is protected") {
			t.Errorf("backfill of the protected app = %q", it.Status)
		}
		if it.App == "other" && it.Status != "attached" {
			t.Errorf("backfill of the open app = %q", it.Status)
		}
	}
}

func TestLostImageRebuildRunsOnLockedApp(t *testing.T) {
	rt, db, gb, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
	protectForTest(t, db, "web")

	if held, _ := rt.holdIfFrozen(ctx, "web", deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "sha2"}, "web:sha2", store.DeployAttemptSourceWebhook); !held {
		t.Fatal("a new commit passed the protection")
	}
	if v := rt.BuiltImageLost(ctx, desired); !strings.Contains(v.Next, "was queued") {
		t.Fatalf("verdict = %+v, want a queued rebuild", v)
	}
	re := rebuildsOf(t, db, built.ID)
	if len(re) != 1 {
		t.Fatalf("rebuilds = %+v", re)
	}
	if got := gb.awaitStart(t); got != re[0].ID {
		t.Fatalf("queue ran %s, want the rebuild %s", got, re[0].ID)
	}
	gb.release <- struct{}{}
	awaitAttemptStatus(t, db, re[0].ID, store.DeployAttemptStatusSucceeded)
}

func TestLockIsHiddenFromOtherTeams(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	protectForTest(t, f.db, appA)
	protectForTest(t, f.db, appB)
	owner := withCookie(f.cookies[store.TeamRoleOwner])
	for _, tail := range []string{"/files", "/health/self-heal"} {
		method := http.MethodPut
		body := `{}`
		if tail == "/health/self-heal" {
			method, body = http.MethodPatch, `{"override":"on"}`
		}
		if code, got := teamDo(t, f.rt, method, "/api/v1/apps/"+appB+tail, body, owner); code != http.StatusNotFound || strings.Contains(got, "protected") {
			t.Errorf("%s of another team's app = %d %s, want 404", tail, code, got)
		}
		if code, got := teamDo(t, f.rt, method, "/api/v1/apps/"+appA+tail, body, owner); code != http.StatusLocked {
			t.Errorf("%s of the own app = %d %s, want 423", tail, code, got)
		}
	}
}

func TestLockedAppAllowsSafetyActions(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	protectForTest(t, db, "web")
	for _, tc := range []struct {
		method, path, body string
		locked             bool
	}{
		{http.MethodPatch, "/api/v1/apps/web/health/self-heal", `{"override":"off"}`, false},
		{http.MethodPatch, "/api/v1/apps/web/health/self-heal", `{"override":"on"}`, true},
		{http.MethodPatch, "/api/v1/apps/web/health/self-heal", `{"override":"inherit"}`, true},
		{http.MethodDelete, "/api/v1/apps/web/restart-schedule", "", false},
		{http.MethodPut, "/api/v1/apps/web/restart-schedule", `{}`, true},
		{http.MethodPut, "/api/v1/apps/web/loadbalancer/upstreams/a", `{"admin_state":"draining"}`, false},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, tc.method, tc.path, tc.body))
		if (rec.Code == http.StatusLocked) != tc.locked {
			t.Errorf("%s %s %s = %d %s, want locked=%v", tc.method, tc.path, tc.body, rec.Code, rec.Body, tc.locked)
		}
	}
	if svc, err := db.GetDesiredService(context.Background(), "web"); err != nil || svc.Health == nil || svc.Health.SelfHealOverride != store.SelfHealOff {
		t.Errorf("self-heal after turning it off = %+v, %v", svc, err)
	}
}

func TestComposeDeployKeepsLockedMemberWithSecretsAndFiles(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithComposeSecrets(secrets.NewManager(db, mk)))
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/apps/stack/compose"
	body := `
services:
  db:
    image: postgres:16-alpine
    environment: {POSTGRES_PASSWORD: $SERVICE_PASSWORD_DB}
    configs: [{source: tune, target: /etc/tune.conf}]
  web:
    image: nginx:1.27
    ports: ["80"]
    environment: {DB_PASSWORD: $SERVICE_PASSWORD_DB}
configs:
  tune:
    content: "max_connections = 50"
`
	composeDo(t, rt, cookie, http.MethodPost, path, body, http.StatusOK)
	protectForTest(t, db, "stack-db")
	before, err := db.GetDesiredService(context.Background(), "stack-db")
	if err != nil {
		t.Fatal(err)
	}
	composeDo(t, rt, cookie, http.MethodPost, path, strings.Replace(body, "nginx:1.27", "nginx:1.28", 1), http.StatusOK)
	if after, err := db.GetDesiredService(context.Background(), "stack-db"); err != nil || after.Rev != before.Rev {
		t.Errorf("protected member was written: %+v, %v", after, err)
	}
	got := string(composeDo(t, rt, cookie, http.MethodPost, path, strings.Replace(body, "= 50", "= 90", 1), http.StatusLocked))
	if !strings.Contains(got, "stack-db would change: files") {
		t.Errorf("refusal = %s", got)
	}
}

func TestComposeLockGatePreview(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedApp(t, db, "stack-db")
	protectForTest(t, db, "stack-db")
	next := store.DesiredService{Name: "stack-db", Image: "img:v1", Env: map[string]string{"SMTP_HOST": "mail.example.com"}}
	secretEnv := map[string][]string{"db": {"SMTP_PASSWORD"}}
	caught := next
	caught.SecretEnv = store.SecretEnvRefsFromNames(secretEnv["db"])
	catchPreviewMailService(&caught, nil)
	remembered := next
	remembered.Resources = &store.ServiceResources{MemoryBytes: 512 << 20}

	for name, tc := range map[string]struct {
		in   composeLockInput
		prev store.DesiredService
		want int
	}{
		"template memory is kept":   {composeLockInput{templateID: "any"}, remembered, http.StatusOK},
		"memory without a template": {composeLockInput{}, remembered, http.StatusLocked},
		"preview mail is caught":    {composeLockInput{secretEnv: secretEnv, preview: &composePreview{mail: &previewMailCatch{}}}, caught, http.StatusOK},
		"mail without the catcher":  {composeLockInput{secretEnv: secretEnv, noCaller: true}, caught, http.StatusLocked},
	} {
		in := tc.in
		in.app, in.previous, in.next = "stack", []store.DesiredService{tc.prev}, []store.DesiredService{next}
		in.pending = &pendingComposeSecrets{rt: rt}
		w := httptest.NewRecorder()
		_, ok := rt.composeLockGate(w, httptest.NewRequest(http.MethodPost, "/api/v1/apps/stack/compose", nil), in)
		if ok != (tc.want == http.StatusOK) || w.Code != tc.want {
			t.Errorf("%s: ok=%v status=%d %s, want %d", name, ok, w.Code, w.Body, tc.want)
		}
	}
	// Only the deploy without a caller leaves a note, the others answer a person.
	if got := lockNotes(t, db, "stack-db"); len(got) != 1 || got[0] != "Automatic stack deploy refused" {
		t.Errorf("timeline = %v", got)
	}
}

func TestLockedSiblingReleasesTheRebuildClaim(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
	row, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	row.Image = desired.Image
	if err := db.SaveDesiredService(ctx, *row); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "web-worker")
	protectForTest(t, db, "web-worker")
	if why := rt.claimLostImageRebuild(ctx, rt.appEvents(), desired, built, "sha1"); why != "" {
		t.Fatal(why)
	}
	for _, tc := range []struct {
		name    string
		req     deploy.HeldRequest
		claimed bool
	}{
		{"another deploy", deploy.HeldRequest{}, true},
		{"the rebuild", deploy.HeldRequest{LostImage: true}, false},
	} {
		if why := rt.siblingNamesRefusal(replayContext(ctx, tc.req), "web", "", []string{"web", "web-worker"}); !strings.Contains(why, "apps unprotect web-worker") {
			t.Fatalf("%s: refusal = %q", tc.name, why)
		}
		if claimed, err := rebuildClaimed(ctx, rt.appEvents(), "web", desired.Image); err != nil || claimed != tc.claimed {
			t.Errorf("%s: claimed = %v, %v, want %v", tc.name, claimed, err, tc.claimed)
		}
	}
}

func TestPushLeavesLockedAdditionalService(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web-worker")
	protectForTest(t, db, "web-worker")
	if failed, _ := rt.deployAdditionalServices(ctx, map[string]store.GitSourceBuild{"web-worker": {}}, t.TempDir(), "sha1", store.DeployAttemptSourceWebhook); failed != 1 {
		t.Errorf("failed = %d, want the protected service counted", failed)
	}
	if got := lockNotes(t, db, "web-worker"); len(got) != 1 {
		t.Errorf("timeline = %v", got)
	}
	if attempts, err := db.ListDeployAttempts(ctx, "web-worker"); err != nil || len(attempts) != 0 {
		t.Errorf("attempts = %v, %v, want none", attempts, err)
	}
}

func TestAdditionalServiceAttemptKeepsDeploySource(t *testing.T) {
	rt, db, gb, _ := newWebhookQueueRouter(t)
	close(gb.release) // the call below is synchronous, so no build may wait
	ctx := context.Background()
	seedApp(t, db, "web-worker")
	rt.deployAdditionalServices(ctx, map[string]store.GitSourceBuild{"web-worker": {}}, t.TempDir(), "sha1", store.DeployAttemptSourceManual)
	attempts, err := db.ListDeployAttempts(ctx, "web-worker")
	if err != nil || len(attempts) != 1 || attempts[0].Source != store.DeployAttemptSourceManual {
		t.Errorf("attempts = %+v, %v, want one manual", attempts, err)
	}
}
