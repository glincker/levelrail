package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagekeep"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/registrycatalog"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var (
	keepTestDigest = "sha256:" + strings.Repeat("a", 64)
	keepTestCopy   = "sha256:" + strings.Repeat("b", 64)
)

const keepTestRepo = "registry.example.com/team/web"

type keepFakeEngine struct {
	mu     sync.Mutex
	pushed []string
	// gate, when set, holds every push until it is closed.
	gate    chan struct{}
	waiting atomic.Bool
}

func (f *keepFakeEngine) pushes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.pushed)
}

func (f *keepFakeEngine) InspectImageDetails(context.Context, string) (*docker.ImageDetails, error) {
	return &docker.ImageDetails{ID: "sha256:local", ConfigDigest: "sha256:config", OS: "linux", Arch: "arm", Variant: "v7"}, nil
}

func (f *keepFakeEngine) ListAllImages(context.Context) ([]docker.ImageRecord, error) {
	return []docker.ImageRecord{{ID: "sha256:local", RepoDigests: []string{keepTestRepo + "@" + keepTestDigest}, SizeBytes: 42}}, nil
}

func (f *keepFakeEngine) ImageLayerHistory(context.Context, string) ([]docker.ImageLayer, error) {
	return nil, nil
}
func (f *keepFakeEngine) RemoveImage(context.Context, string) error                     { return nil }
func (f *keepFakeEngine) PullImage(context.Context, string, *docker.RegistryAuth) error { return nil }
func (f *keepFakeEngine) TagImage(context.Context, string, string) error                { return nil }
func (f *keepFakeEngine) UntagImage(context.Context, string) error                      { return nil }
func (f *keepFakeEngine) PushImage(_ context.Context, ref string, _ *docker.RegistryAuth) (string, error) {
	if f.gate != nil {
		f.waiting.Store(true)
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushed = append(f.pushed, ref)
	return keepTestCopy, nil
}

// keepFakeRegistry answers per digest or tag; what it does not list is not found.
type keepFakeRegistry struct {
	mu      sync.Mutex
	digests map[string]string
	errs    map[string]error
	noLogin bool
	asked   map[string]int
}

func (f *keepFakeRegistry) set(want, digest string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.digests[want], f.errs[want] = digest, err
}

func (f *keepFakeRegistry) ManifestDigest(context.Context, string, *docker.RegistryAuth) (string, error) {
	return "", imageupdate.ErrImageNotFound
}

func (f *keepFakeRegistry) Lookup(_ context.Context, _, want string, auth *docker.RegistryAuth) (imageupdate.Answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked[want]++
	out := imageupdate.Answer{LoginSent: auth != nil && !f.noLogin}
	if err := f.errs[want]; err != nil {
		return out, err
	}
	if out.Digest = f.digests[want]; out.Digest == "" {
		return out, imageupdate.ErrImageNotFound
	}
	return out, nil
}

// keepFakeCatalog records the manifests the built-in registry was told to delete.
type keepFakeCatalog struct {
	RegistryCatalogClient
	deleted []string
}

func (f *keepFakeCatalog) TagInfo(context.Context, string, string, string, string, string) (registrycatalog.TagInfo, error) {
	return registrycatalog.TagInfo{}, nil
}

func (f *keepFakeCatalog) DeleteManifest(_ context.Context, _, _, _, repository, digest string) error {
	f.deleted = append(f.deleted, repository+"@"+digest)
	return nil
}

type keepFakeSecrets struct{}

func (keepFakeSecrets) Resolve(context.Context, string, string) (string, error) { return "pw", nil }

// Tests using it stay serial: every copy shares one process-wide image lock.
func keepTestSetup(t *testing.T) (*Router, *store.DB, *http.Cookie, *keepFakeEngine, *keepFakeRegistry) {
	t.Helper()
	rt, db := newTestRouter(t)
	engine := &keepFakeEngine{}
	rt.imageInventory = func(string) (docker.ImageInventory, error) { return engine, nil }
	registry := &keepFakeRegistry{digests: map[string]string{keepTestCopy: keepTestCopy}, errs: map[string]error{}, asked: map[string]int{}}
	rt.imageManifests = registry
	rt.registryCatalogSecrets = keepFakeSecrets{}
	ctx := context.Background()
	if err := db.UpdateRegistrySettings(ctx, store.RegistrySettings{Enabled: true, Host: "kept.example.com", Username: "levelrail"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: keepTestRepo + "@" + keepTestDigest, Port: 80}); err != nil {
		t.Fatal(err)
	}
	return rt, db, loginTestSession(t, rt, db), engine, registry
}

func keepCall(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string, want int, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

const keepAllPath = "/api/v1/images/keep"

func keepPlanOf(t *testing.T, rt *Router, cookie *http.Cookie) imageKeepResponse {
	t.Helper()
	var plan imageKeepResponse
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"all":true,"dry_run":true}`, http.StatusOK, &plan)
	return plan
}

func keepWait(t *testing.T, rt *Router, cookie *http.Cookie) imageKeepResponse {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		var job imageKeepResponse
		keepCall(t, rt, cookie, http.MethodGet, keepAllPath+"/job", "", http.StatusOK, &job)
		if job.State == imageKeepFinished {
			return job
		}
	}
	t.Fatal("job did not finish")
	return imageKeepResponse{}
}

// imageKeepRun plans and copies every app's image and waits for the end.
func imageKeepRun(t *testing.T, rt *Router, cookie *http.Cookie) imageKeepResponse {
	t.Helper()
	plan := keepPlanOf(t, rt, cookie)
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"all":true,"plan_hash":"`+plan.PlanHash+`"}`, http.StatusAccepted, nil)
	return keepWait(t, rt, cookie)
}

func keepDocker(free int64) *diskguard.Guard {
	return diskguard.New("", "/docker", diskguard.Thresholds{LowFree: 100, CriticalFree: 50}, func(string) (int64, int64, error) { return free, 1 << 20, nil }, nil)
}

// keepScopedToken saves the token "tok-scoped", which sees every app until keepDenyApp.
func keepScopedToken(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "scoped", Name: "scoped", TokenHash: hashToken("tok-scoped"), Abilities: []string{AbilityRead, AbilityWriteSensitive}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func keepDenyApp(t *testing.T, db *store.DB, app string) {
	t.Helper()
	ctx := context.Background()
	doc := `{"Statement":[{"Effect":"Deny","Action":["read","write:sensitive"],"Resource":["app:` + app + `"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_keep", Name: "keep", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_keep", "pol_keep", store.PrincipalTypeToken, "scoped"); err != nil {
		t.Fatal(err)
	}
}

func keepScopedCall(rt *Router, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, "tok-scoped"))
	return rec
}

func TestImageUpstream_GoneNeedsProvenAccess(t *testing.T) {
	rt, db, cookie, _, registry := keepTestSetup(t)
	ctx := context.Background()
	check := func() imageUpstreamResponse {
		t.Helper()
		var got imageUpstreamResponse
		keepCall(t, rt, cookie, http.MethodPost, "/api/v1/images/upstream/check", "", http.StatusOK, &got)
		return got
	}
	age := func(change func(*store.ImageUpstream)) {
		t.Helper()
		rows, err := db.ListImageUpstream(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows = %+v, %v", rows, err)
		}
		rows[0].AskedAt = time.Now().Add(-48 * time.Hour)
		if change != nil {
			change(&rows[0])
		}
		if err := db.SaveImageUpstream(ctx, rows[0]); err != nil {
			t.Fatal(err)
		}
	}

	if got := check(); got.Gone != 0 || got.Images[0].State != imagekeep.StateNotChecked || got.Images[0].CheckedAt != nil {
		t.Fatalf("never read = %+v", got)
	}
	// Read with a login before, but asked without one now.
	age(func(u *store.ImageUpstream) { u.ReadOK, u.ReadLogin = true, true })
	if got := check(); got.Gone != 0 {
		t.Fatalf("login no longer sent = %+v", got)
	}
	age(func(u *store.ImageUpstream) { u.ReadLogin = false })
	if got := check(); got.Gone != 1 || got.GoneWithoutCopy != 1 || got.Checked != 1 {
		t.Fatalf("read before = %+v", got)
	}
	age(nil)
	registry.set(keepTestDigest, "", imageupdate.ErrRateLimited)
	if got := check(); got.Gone != 1 {
		t.Fatalf("a rate limit replaced the answer: %+v", got)
	}
	feed := func(req *http.Request) []attention.Item {
		return rt.goneImageAttentionItems(req, []string{AbilityRead})
	}
	if items := feed(authedRequest(t, cookie, http.MethodGet, "/", "")); len(items) != 1 || items[0].Subject != "web" || items[0].Title != "The image of web is gone from its registry" {
		t.Fatalf("feed = %+v", items)
	}
	// The answer is cached now, and still hidden from a caller who may not read the app.
	keepScopedToken(t, db)
	keepDenyApp(t, db, "web")
	if items := feed(bearerRequest(http.MethodGet, "/", "", "tok-scoped")); len(items) != 0 {
		t.Fatalf("hidden app in feed = %+v", items)
	}
}

func TestImageUpstream_ChecksTagOfPinnedReference(t *testing.T) {
	rt, db, cookie, _, registry := keepTestSetup(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: keepTestRepo + ":1@" + keepTestDigest, Port: 80}); err != nil {
		t.Fatal(err)
	}
	registry.set(keepTestDigest, keepTestDigest, nil)
	registry.set("1", keepTestCopy, nil)
	var got imageUpstreamResponse
	keepCall(t, rt, cookie, http.MethodPost, "/api/v1/images/upstream/check", "", http.StatusOK, &got)
	if got.Images[0].State != imagekeep.StateMoved {
		t.Fatalf("check = %+v", got)
	}
}

func TestCheckUpstream_OldestFirstAndHostBackoff(t *testing.T) {
	rt, db, _, _, registry := keepTestSetup(t)
	ctx := context.Background()
	newer, older := "sha256:"+strings.Repeat("1", 64), "sha256:"+strings.Repeat("2", 64)
	var images []outsideImage
	for digest, age := range map[string]time.Duration{newer: 30 * time.Hour, older: 60 * time.Hour} {
		images = append(images, outsideImage{svc: store.DesiredService{Name: digest[7:9], Image: keepTestRepo + "@" + digest}, repo: keepTestRepo, digest: digest})
		if err := db.SaveImageUpstream(ctx, store.ImageUpstream{SourceRepo: keepTestRepo, SourceDigest: digest, State: imagekeep.StateAvailable, AskedState: imagekeep.StateAvailable, AskedAt: time.Now().Add(-age)}); err != nil {
			t.Fatal(err)
		}
	}
	registry.set(older, "", imageupdate.ErrRateLimited)
	// The second pass finds the registry still inside its pause.
	for pass := range 2 {
		if _, _, err := rt.checkUpstream(ctx, db, images, 24*time.Hour); err != nil {
			t.Fatal(err)
		}
		if registry.asked[older] != 1 || registry.asked[newer] != 0 {
			t.Fatalf("pass %d asked %v", pass, registry.asked)
		}
	}
}

func TestImageKeep_CopiesAndRefusesRemovalWhileInUse(t *testing.T) {
	rt, db, cookie, engine, _ := keepTestSetup(t)

	plan := keepPlanOf(t, rt, cookie)
	if len(plan.Items) != 1 || plan.Items[0].Status != keepReady || plan.TotalBytes != 42 || engine.pushes() != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"all":true,"plan_hash":"stale"}`, http.StatusConflict, nil)

	if done := imageKeepRun(t, rt, cookie); done.Kept != 1 || done.Failed != 0 {
		t.Fatalf("keep = %+v", done)
	}
	rows, err := db.ListKeptImages(context.Background())
	if err != nil || len(rows) != 1 || rows[0].CopyDigest != keepTestCopy || rows[0].ConfigDigest != "sha256:config" || rows[0].Platform != "linux/arm/v7" {
		t.Fatalf("records = %+v, %v", rows, err)
	}

	var removal keptImageRemoveResponse
	keepCall(t, rt, cookie, http.MethodDelete, keepAllPath+"/"+rows[0].ID+"?dry_run=true", "", http.StatusOK, &removal)
	if !removal.Blocked || len(removal.Image.UsedBy) != 1 {
		t.Fatalf("removal plan = %+v", removal)
	}
	keepCall(t, rt, cookie, http.MethodDelete, keepAllPath+"/"+rows[0].ID+"?plan_hash="+removal.PlanHash, "", http.StatusConflict, nil)

	inUse, err := registryTagSource{rt: rt}.InUse(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	repo := strings.TrimPrefix(imagekeep.Repo(rows[0].CopyRef), "kept.example.com/")
	if !inUse[repo][imagekeep.CopyTag(keepTestDigest)] {
		t.Fatalf("cleanup does not protect the copy: %v", inUse)
	}
}

// Not parallel: the lock of an image is shared by the process, and other tests here copy the same one.
func TestImageKeep_RemovesUnusedCopy(t *testing.T) {
	rt, db, cookie, _, _ := keepTestSetup(t)
	catalog := &keepFakeCatalog{}
	rt.registryCatalog = catalog
	imageKeepRun(t, rt, cookie)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "registry.example.com/team/other:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	var list keptImageList
	keepCall(t, rt, cookie, http.MethodGet, keepAllPath, "", http.StatusOK, &list)
	if len(list.Images) != 1 || len(list.Images[0].UsedBy) != 0 {
		t.Fatalf("list = %+v", list)
	}
	var res keptImageRemoveResponse
	path := keepAllPath + "/" + list.Images[0].ID
	keepCall(t, rt, cookie, http.MethodDelete, path+"?dry_run=true", "", http.StatusOK, &res)
	if res.Blocked {
		t.Fatalf("plan = %+v", res)
	}
	keepCall(t, rt, cookie, http.MethodDelete, path+"?plan_hash="+res.PlanHash, "", http.StatusOK, &res)
	rows, err := db.ListKeptImages(context.Background())
	if err != nil || len(rows) != 0 || !res.Removed || res.CopyRemains || len(catalog.deleted) != 1 || !strings.HasSuffix(catalog.deleted[0], "@"+keepTestCopy) {
		t.Fatalf("removal = %+v, rows %v, deleted %v, %v", res, rows, catalog.deleted, err)
	}
}

func TestImageKeep_RefusesRemovalOfPinnedOrScheduledImage(t *testing.T) {
	source := keepTestRepo + "@" + keepTestDigest
	pin := func(ctx context.Context, db *store.DB) error { return db.PinDeploy(ctx, "web", "old", "someone") }
	cases := []struct {
		name  string
		setup func(ctx context.Context, db *store.DB) error
		want  int
	}{
		{"nothing needs it", func(context.Context, *store.DB) error { return nil }, http.StatusOK},
		{"pinned", pin, http.StatusConflict},
		{"pins unreadable", func(ctx context.Context, db *store.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE deploy_pins`)
			return err
		}, http.StatusInternalServerError},
		{"scheduled", func(ctx context.Context, db *store.DB) error {
			_, err := db.CreateScheduledDeploy(ctx, store.ScheduledDeploy{ServiceName: "web", Kind: store.ScheduledDeployKindImage, Image: source, RunAt: time.Now().Add(time.Hour)})
			return err
		}, http.StatusConflict},
		{"waiting for approval", func(ctx context.Context, db *store.DB) error {
			return db.SaveDeployApproval(ctx, store.DeployApproval{
				ID: "apr", ServiceName: "web", Action: store.DeployApprovalActionDeploy, Image: source, Status: store.DeployApprovalStatusPending,
				CreatedAt: store.FormatAuditTime(time.Now()), ExpiresAt: store.FormatAuditTime(time.Now().Add(time.Hour)),
			})
		}, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie, _, _ := keepTestSetup(t)
			ctx := context.Background()
			rt.registryCatalog = &keepFakeCatalog{}
			imageKeepRun(t, rt, cookie)
			const now = "registry.example.com/team/other:1"
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: now, Port: 80}); err != nil {
				t.Fatal(err)
			}
			setSessionLimit(t, rt, runtimesettings.KeyAppImageKeepOverrides, `{"web":2}`)
			for i, a := range []store.DeployAttempt{
				{ID: "new", Image: now, ImageDigest: "sha256:" + strings.Repeat("1", 64)},
				{ID: "mid", Image: now, ImageDigest: "sha256:" + strings.Repeat("2", 64)},
				{ID: "old", Image: keepTestRepo + ":1", ImageDigest: keepTestDigest},
			} {
				a.ServiceName, a.Status, a.StartedAt = "web", store.DeployAttemptStatusSucceeded, time.Now().Add(-time.Duration(i)*time.Hour)
				if err := db.SaveDeployAttempt(ctx, a); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := db.ListKeptImages(ctx)
			if err != nil || len(rows) != 1 {
				t.Fatalf("records = %v, %v", rows, err)
			}
			path := keepAllPath + "/" + rows[0].ID
			// The plan is from before, so only the check at removal time can refuse.
			var plan keptImageRemoveResponse
			keepCall(t, rt, cookie, http.MethodDelete, path+"?dry_run=true", "", http.StatusOK, &plan)
			if plan.Blocked {
				t.Fatalf("plan = %+v", plan)
			}
			if err := c.setup(ctx, db); err != nil {
				t.Fatal(err)
			}
			keepCall(t, rt, cookie, http.MethodDelete, path+"?plan_hash="+plan.PlanHash, "", c.want, nil)
			if rows, err = db.ListKeptImages(ctx); err != nil || (len(rows) == 0) != (c.want == http.StatusOK) {
				t.Fatalf("records after = %v, %v", rows, err)
			}
		})
	}
}

func TestImageKeep_BusyAnswerHidesUnseenCopy(t *testing.T) {
	rt, db, cookie, _, _ := keepTestSetup(t)
	imageKeepRun(t, rt, cookie)
	rows, err := db.ListKeptImages(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("records = %v, %v", rows, err)
	}
	keepScopedToken(t, db)
	defer lockAppName(keptLockName(keepTestRepo, keepTestDigest))()
	path := keepAllPath + "/" + rows[0].ID
	if rec := keepScopedCall(rt, http.MethodDelete, path, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeImageKeepBusy) {
		t.Fatalf("visible = %d %s", rec.Code, rec.Body)
	}
	keepDenyApp(t, db, "web")
	hidden, missing := keepScopedCall(rt, http.MethodDelete, path, ""), keepScopedCall(rt, http.MethodDelete, keepAllPath+"/nope", "")
	// Each answer carries its own request id.
	same := func(rec *httptest.ResponseRecorder) string {
		before, _, _ := strings.Cut(rec.Body.String(), `"request_id"`)
		return before
	}
	if hidden.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || same(hidden) != same(missing) {
		t.Fatalf("hidden = %d %s, missing = %d %s", hidden.Code, hidden.Body, missing.Code, missing.Body)
	}
}

func TestImageKeep_JobHidesAppsTheCallerLost(t *testing.T) {
	rt, db, _, _, _ := keepTestSetup(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "zeta", Image: keepTestRepo + "@" + keepTestDigest, Port: 80}); err != nil {
		t.Fatal(err)
	}
	keepScopedToken(t, db)
	read := func(rec *httptest.ResponseRecorder, want int) (out imageKeepResponse) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("code = %d, want %d: %s", rec.Code, want, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	plan := read(keepScopedCall(rt, http.MethodPost, keepAllPath, `{"all":true,"dry_run":true}`), http.StatusOK)
	read(keepScopedCall(rt, http.MethodPost, keepAllPath, `{"all":true,"plan_hash":"`+plan.PlanHash+`"}`), http.StatusAccepted)
	job := func() imageKeepResponse {
		return read(keepScopedCall(rt, http.MethodGet, keepAllPath+"/job", ""), http.StatusOK)
	}
	got := job()
	for deadline := time.Now().Add(20 * time.Second); got.State != imageKeepFinished && time.Now().Before(deadline); got = job() {
		time.Sleep(25 * time.Millisecond)
	}
	if got.Kept != 2 || got.TotalBytes != 42 {
		t.Fatalf("job = %+v", got)
	}
	keepDenyApp(t, db, "zeta")
	if got = job(); len(got.Items) != 1 || got.Items[0].App != "web" || got.Kept != 1 {
		t.Fatalf("job after access was lost = %+v", got)
	}
}

func TestImageKeep_RecordsActorAfterSessionEnded(t *testing.T) {
	rt, db, cookie, engine, _ := keepTestSetup(t)
	ctx := context.Background()
	engine.gate = make(chan struct{})
	open := sync.OnceFunc(func() { close(engine.gate) })
	defer open()
	who := rt.accessActor(authedRequest(t, cookie, http.MethodGet, "/", ""))
	plan := keepPlanOf(t, rt, cookie)
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"all":true,"plan_hash":"`+plan.PlanHash+`"}`, http.StatusAccepted, nil)
	imageKeepJobs.Lock()
	job := imageKeepJobs.byOwner[rt.imageKeepOwnerOf(who)]
	imageKeepJobs.Unlock()
	if job == nil {
		t.Fatalf("no job for %+v", who)
	}
	wait := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %+v", job.snapshot())
			}
		}
	}
	wait(func() bool { return engine.waiting.Load() })
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/logout", ""))
	if after := rt.accessActor(authedRequest(t, cookie, http.MethodGet, "/", "")); after.id != "unknown" {
		t.Fatalf("logout = %d, the session still resolves to %+v", rec.Code, after)
	}
	open()
	wait(func() bool { return job.snapshot().State == imageKeepFinished })
	rows, err := db.ListKeptImages(ctx)
	if err != nil || len(rows) != 1 || rows[0].CreatedBy != who.name {
		t.Fatalf("records = %+v, %v, want creator %q", rows, err, who.name)
	}
	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{Action: auditActionImageKept})
	if err != nil || len(entries) != 1 || entries[0].ActorType != who.kind || entries[0].ActorID != who.id || entries[0].ActorName != who.name {
		t.Fatalf("audit = %+v, %v, want %+v", entries, err, who)
	}
}

func TestImageUpstreamPass_SkipsUntilSomethingIsDue(t *testing.T) {
	rt, db, _, engine, registry := keepTestSetup(t)
	ctx := context.Background()
	registry.set(keepTestDigest, keepTestDigest, nil)
	listed := 0
	rt.imageInventory = func(string) (docker.ImageInventory, error) { listed++; return engine, nil }
	var plan imageUpstreamPlan
	pass := func(want int, why string) {
		t.Helper()
		if err := rt.imageUpstreamPass(ctx, db, &plan); err != nil {
			t.Fatal(err)
		}
		if listed != want {
			t.Fatalf("%s: images listed %d times, want %d", why, listed, want)
		}
	}
	pass(1, "first pass")
	pass(1, "nothing due")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "new", Image: keepTestRepo + "@" + keepTestCopy, Port: 80}); err != nil {
		t.Fatal(err)
	}
	pass(2, "new app")
	plan.next = time.Now().Add(-time.Second)
	pass(3, "due again")
}

func TestSeesUnused_NarrowedCallers(t *testing.T) {
	cases := []struct {
		name  string
		scope resourceScope
		want  bool
	}{
		{"whole server", resourceScope{}, true},
		{"instance member", resourceScope{teams: &teamScope{instance: true}}, true},
		{"other team", resourceScope{teams: &teamScope{}}, false},
		{"restricted", resourceScope{vis: store.Visibility{Restricted: true}}, false},
	}
	for _, c := range cases {
		if got := (bulkPrincipal{scope: &c.scope}).seesUnused(); got != c.want {
			t.Errorf("%s = %v", c.name, got)
		}
	}
}

func TestImageKeep_RunsAsJobAndRechecksCaller(t *testing.T) {
	rt, db, cookie, engine, _ := keepTestSetup(t)
	ctx := context.Background()
	engine.gate = make(chan struct{})
	open := sync.OnceFunc(func() { close(engine.gate) })
	defer open()
	const plain = "keep-job-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_keep", Name: "t", TokenHash: hashToken(plain), Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "zeta", Image: keepTestRepo + "@" + keepTestDigest, Port: 80}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var plan, started imageKeepResponse
	call(http.MethodPost, keepAllPath, `{"all":true,"dry_run":true}`, http.StatusOK, &plan)
	start := `{"all":true,"plan_hash":"` + plan.PlanHash + `"}`
	call(http.MethodPost, keepAllPath, start, http.StatusAccepted, &started)
	if started.State != imageKeepRunning || engine.pushes() != 0 {
		t.Fatalf("started = %+v", started)
	}
	call(http.MethodPost, keepAllPath, start, http.StatusConflict, nil)
	keepCall(t, rt, cookie, http.MethodGet, keepAllPath+"/job", "", http.StatusNotFound, nil)

	owner := imageKeepOwner{rt: rt, kind: "token", id: "tok_keep"}
	imageKeepJobs.Lock()
	job := imageKeepJobs.byOwner[owner]
	imageKeepJobs.Unlock()
	// Wait until the first copy is past its own check, then take the token away.
	wait := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %+v", job.snapshot())
			}
		}
	}
	wait(func() bool { return engine.waiting.Load() })
	if err := db.RevokeAPIToken(ctx, "tok_keep"); err != nil {
		t.Fatal(err)
	}
	open()
	wait(func() bool { return job.snapshot().State == imageKeepFinished })
	got := job.snapshot()
	if got.Items[0].Status != keepDone || got.Items[1].Status != keepFailed || engine.pushes() != 1 {
		t.Fatalf("job = %+v, %d pushes", got, engine.pushes())
	}
}

func TestImageKeep_PlanReadsRecordedCopyBack(t *testing.T) {
	rt, _, cookie, engine, registry := keepTestSetup(t)
	imageKeepRun(t, rt, cookie)
	if plan := keepPlanOf(t, rt, cookie); plan.Items[0].Status != keepExists {
		t.Fatalf("plan = %+v", plan.Items)
	}
	registry.set(keepTestCopy, "", imageupdate.ErrRateLimited)
	if plan := keepPlanOf(t, rt, cookie); plan.Items[0].Status != keepExists {
		t.Fatalf("a rate limit made the copy look lost: %+v", plan.Items)
	}
	registry.set(keepTestCopy, "", imageupdate.ErrImageNotFound)
	plan := keepPlanOf(t, rt, cookie)
	if plan.Items[0].Status != keepReady || plan.Items[0].Reason == "" {
		t.Fatalf("plan = %+v", plan.Items)
	}
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"all":true,"plan_hash":"`+plan.PlanHash+`"}`, http.StatusAccepted, nil)
	keepWait(t, rt, cookie)
	if engine.pushes() != 2 {
		t.Fatalf("%d pushes, want a second copy", engine.pushes())
	}
}

func TestImageKeep_RefusesRegistryItCannotCheck(t *testing.T) {
	rt, _, cookie, engine, registry := keepTestSetup(t)
	registry.noLogin = true
	got := imageKeepRun(t, rt, cookie)
	if got.Failed != 1 || !strings.Contains(got.Items[0].Reason, "signs in through another host") || engine.pushes() != 0 {
		t.Fatalf("job = %+v, %d pushes", got, engine.pushes())
	}
}

func TestCopyImage_SkipsCopyMadeWhileWaiting(t *testing.T) {
	rt, db, cookie, engine, _ := keepTestSetup(t)
	ctx := context.Background()
	imageKeepRun(t, rt, cookie)
	svc, err := rt.apps.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	it := imageKeepItem{App: "web", Image: svc.Image, Digest: keepTestDigest, Destination: "kept.example.com/x", source: outsideImage{repo: keepTestRepo}}
	ref, err := rt.copyImage(ctx, db, engine, *svc, it, keepTarget{}, "someone")
	if err != nil || !strings.HasSuffix(ref, "@"+keepTestCopy) || engine.pushes() != 1 {
		t.Fatalf("copy = %q, %v, %d pushes", ref, err, engine.pushes())
	}
}

func TestKeptImageUses_RollbackTargets(t *testing.T) {
	digest := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	kept := store.KeptImage{SourceRepo: keepTestRepo, SourceDigest: keepTestDigest, CopyRef: "kept.example.com/x@" + keepTestCopy}
	cases := []struct {
		name string
		keep int
		// digests of the successful deploys, newest first
		digests []string
		want    bool
	}{
		{"inside the app's own count", 3, []string{digest("1"), digest("2"), keepTestDigest}, true},
		{"redeploys use one place", 2, []string{digest("1"), digest("1"), digest("1"), keepTestDigest}, true},
		{"past the count", 2, []string{digest("1"), digest("2"), keepTestDigest}, false},
		{"unknown digest", 2, []string{digest("1"), ""}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db, _, _, _ := keepTestSetup(t)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: keepTestRepo + "@" + digest("1"), Port: 80}); err != nil {
				t.Fatal(err)
			}
			setSessionLimit(t, rt, runtimesettings.KeyAppImageKeepOverrides, fmt.Sprintf(`{"web":%d}`, c.keep))
			for i, d := range c.digests {
				if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
					ID: fmt.Sprintf("a%d", i), ServiceName: "web", Image: keepTestRepo + ":1", ImageDigest: d,
					Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Duration(i) * time.Hour),
				}); err != nil {
					t.Fatal(err)
				}
			}
			uses, err := rt.keptImageUses(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(keptImageUsers(uses, kept)) > 0; got != c.want {
				t.Fatalf("in use = %v, want %v (%+v)", got, c.want, uses)
			}
		})
	}
}

type pinReadCounter struct {
	*store.DB
	reads int
}

func (c *pinReadCounter) ListRollbackPinsForServices(ctx context.Context, names []string) (map[string][]store.RollbackPin, error) {
	c.reads++
	return c.DB.ListRollbackPinsForServices(ctx, names)
}

func TestKeptImageUses_ReadsPinsOnce(t *testing.T) {
	rt, db, _, _, _ := keepTestSetup(t)
	ctx := context.Background()
	for _, name := range []string{"one", "two", "three"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	counter := &pinReadCounter{DB: db}
	rt.deployGate = counter
	if _, err := rt.keptImageUses(ctx); err != nil {
		t.Fatal(err)
	}
	if counter.reads != 1 {
		t.Fatalf("pin reads = %d, want 1", counter.reads)
	}
}

func TestImageKeep_RefusesOnLowDisk(t *testing.T) {
	rt, _, cookie, engine, _ := keepTestSetup(t)
	var plan imageKeepResponse
	keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"apps":["web","nope"],"dry_run":true}`, http.StatusOK, &plan)
	if len(plan.Items) != 2 || plan.Items[0].Status != keepNotFound {
		t.Fatalf("plan = %+v", plan.Items)
	}
	// 20 is below the floor of 50 already; 80 is above it until the 42 byte copy is stored.
	for _, free := range []int64{20, 80} {
		rt.SetDiskGuard(keepDocker(free))
		keepCall(t, rt, cookie, http.MethodPost, keepAllPath, `{"apps":["web","nope"],"plan_hash":"`+plan.PlanHash+`"}`, http.StatusInsufficientStorage, nil)
	}
	if err := rt.keepSpaceError("saved-login", 42); err != nil {
		t.Fatalf("another registry does not use this disk: %v", err)
	}
	if engine.pushes() != 0 {
		t.Fatalf("pushed %v", engine.pushed)
	}
}
