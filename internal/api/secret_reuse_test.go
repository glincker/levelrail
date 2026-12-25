package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	reusedValue    = "sk_live_7c1f9e42ab58"
	reuseNewValue  = "sk_live_replaced_0001"
	reuseFindPath  = "/api/v1/secrets/reuse"
	reuseSharePath = reuseFindPath + "/share"
	reuseSwapPath  = reuseFindPath + "/replace"
	reuseOneProj   = `{"project":"proj_1"}`
)

type reuseFixture struct {
	rt     *Router
	db     *store.DB
	mgr    *secrets.Manager
	cookie *http.Cookie
	logs   *strings.Builder
}

// newReuseFixture has web and api with one value, and worker without it, in one project.
func newReuseFixture(t *testing.T) *reuseFixture {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	f := &reuseFixture{db: db, mgr: secrets.NewManager(db, mk), logs: &strings.Builder{}}
	f.rt = NewRouter(slog.New(slog.NewTextHandler(f.logs, nil)), testBrand(), db, WithSecretSetter(f.mgr))
	f.cookie = loginTestSession(t, f.rt, db)
	if err := db.SaveProject(context.Background(), store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	f.app(t, "web", map[string]string{"STRIPE_KEY": reusedValue})
	f.app(t, "api", map[string]string{"STRIPE_KEY": reusedValue})
	f.stepUp(t)
	return f
}

func (f *reuseFixture) app(t *testing.T, name string, held map[string]string) {
	t.Helper()
	ctx := context.Background()
	svc := store.DesiredService{Name: name, Image: "img:v1", Port: 3000}
	for key, value := range held {
		svc.SecretEnv = append(svc.SecretEnv, store.SecretEnvRef{Name: key})
		if err := f.mgr.SetValueGuarded(ctx, name, key, value, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := f.db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
		t.Fatal(err)
	}
}

func (f *reuseFixture) stepUp(t *testing.T) {
	t.Helper()
	body := `{"method":"password","password":"` + testAdminPassword + `","action":"reveal","app":"` + secretReuseStepUpScope + `"}`
	f.post(t, "/api/v1/auth/step-up", body, http.StatusOK, nil)
}

func (f *reuseFixture) post(t *testing.T, path, body string, want int, out any) string {
	t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodPost, path, body))
	if rec.Code != want {
		t.Fatalf("POST %s = %d, want %d: %s", path, rec.Code, want, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Body.String()
}

func (f *reuseFixture) find(t *testing.T) []apiclient.SecretReuseGroup {
	t.Helper()
	var list apiclient.SecretReuseList
	f.post(t, reuseFindPath, reuseOneProj, http.StatusOK, &list)
	return list.Groups
}

func reuseBody(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// share plans and applies the only group and returns the outcome.
func (f *reuseFixture) share(t *testing.T, allowNew bool) apiclient.SecretReuseShareResult {
	t.Helper()
	groups := f.find(t)
	if len(groups) != 1 {
		t.Fatalf("groups = %+v, want 1", groups)
	}
	req := apiclient.SecretReuseShareRequest{Group: groups[0].ID, Project: "proj_1", To: apiclient.SecretReuseTarget{Kind: "project", ID: "proj_1"}, AllowNewApps: allowNew}
	var out apiclient.SecretReuseShareResult
	f.post(t, reuseSharePath, reuseBody(t, req), http.StatusOK, &out)
	if !out.DryRun {
		t.Fatal("a request without dry_run was applied")
	}
	apply := false
	req.DryRun, req.PlanHash = &apply, out.PlanHash
	f.post(t, reuseSharePath, reuseBody(t, req), http.StatusOK, &out)
	return out
}

func reuseStatus(rows []apiclient.SecretReuseRow, app string) string {
	i := slices.IndexFunc(rows, func(r apiclient.SecretReuseRow) bool { return r.App == app })
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(rows[i].Status+":"+rows[i].Reason, ":")
}

// effective is the value an app starts with: its own secret, else the project's.
func (f *reuseFixture) effective(t *testing.T, app string) string {
	t.Helper()
	ctx := context.Background()
	svc, err := f.db.GetDesiredService(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(store.SecretEnvNames(svc.SecretEnv), "STRIPE_KEY") {
		v, err := f.mgr.Resolve(ctx, app, "STRIPE_KEY")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	shared, err := f.db.ListProjectEnvVars(ctx, svc.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, plain := shared["STRIPE_KEY"]; plain {
		t.Fatal("the shared copy is a plain variable")
	}
	v, err := f.mgr.Resolve(ctx, store.ProjectEnvSecretsKey(svc.ProjectID), "STRIPE_KEY")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSecretReuseFind_NamesOnly(t *testing.T) {
	f := newReuseFixture(t)
	f.app(t, "mail", map[string]string{"PAYMENT_KEY": reusedValue, "DB_PASS": "postgres"})
	f.app(t, "cron", map[string]string{"DB_PASS": "postgres"})

	var list apiclient.SecretReuseList
	raw := f.post(t, reuseFindPath, reuseOneProj, http.StatusOK, &list)
	if len(list.Groups) != 1 || list.Groups[0].AppCount != 3 || !slices.Equal(list.Groups[0].Keys, []string{"PAYMENT_KEY", "STRIPE_KEY"}) {
		t.Fatalf("groups = %+v", list.Groups)
	}
	entries, err := f.db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, e := range entries {
		row, _ := json.Marshal(e)
		raw += string(row)
		if e.Action == auditActionSecretReuseFind {
			found++
			if !strings.Contains(e.Detail, "STRIPE_KEY") || !strings.Contains(e.Detail, "mail") {
				t.Errorf("audit detail = %s", e.Detail)
			}
		}
	}
	if found != 1 {
		t.Errorf("find audit rows = %d, want 1", found)
	}
	if strings.Contains(raw+f.logs.String(), reusedValue) || strings.Contains(raw, store.HashEnvValue("web", "STRIPE_KEY", reusedValue)) {
		t.Error("a value or its digest left the server")
	}
}

// One app the caller may not reveal closes the whole project, whatever its values are.
func TestSecretReuseFind_NeedsEveryApp(t *testing.T) {
	for name, held := range map[string]map[string]string{
		"same value":  {"STRIPE_KEY": reusedValue},
		"other value": {"STRIPE_KEY": "something-else-entirely"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReuseFixture(t)
			f.app(t, "hidden", held)
			if err := f.db.SaveAppEnvSettings(context.Background(), store.AppEnvSettings{AppName: "hidden", SecretsWriteOnly: true}); err != nil {
				t.Fatal(err)
			}
			body := f.post(t, reuseFindPath, reuseOneProj, http.StatusForbidden, nil)
			if !strings.Contains(body, secretReuseCodeAccess) || strings.Contains(body, "hidden") {
				t.Errorf("refusal = %s", body)
			}
			var list apiclient.SecretReuseList
			if raw := f.post(t, reuseFindPath, `{}`, http.StatusOK, &list); len(list.Groups) != 0 || strings.Contains(raw, "hidden") {
				t.Errorf("answer without a project = %s", raw)
			}
		})
	}
}

func TestSecretReuse_RevealPolicyApplies(t *testing.T) {
	f := newReuseFixture(t)
	group := f.find(t)[0].ID
	other := *f
	other.cookie = sessionCookieForTest(t, f.rt, storeUserWithAbilitiesForTest(t, f.db, "op@example.test", []string{AbilityRoot}).ID)
	for path, body := range map[string]string{
		reuseFindPath:  reuseOneProj,
		reuseSharePath: `{"group":"` + group + `","to":{"kind":"project","id":"proj_1"}}`,
		reuseSwapPath:  `{"group":"` + group + `"}`,
	} {
		if got := other.post(t, path, body, http.StatusForbidden, nil); !strings.Contains(got, errCodeStepUpRequired) {
			t.Errorf("%s without a step-up = %s", path, got)
		}
	}

	owner := storeUserWithAbilitiesForTest(t, f.db, "bot-owner@example.test", []string{AbilityRoot})
	const plain = "reuse-agent-token"
	if err := f.db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRoot, AbilitySecretsReveal}, OwnerUserID: owner.ID, AgentName: "bot", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{reuseFindPath, reuseSharePath, reuseSwapPath} {
		if rec := gateDo(f.rt, http.MethodPost, path, plain, `{"value":"x","dry_run":false}`); rec.Code != http.StatusForbidden {
			t.Errorf("agent on %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	t.Setenv(envSecretReveal, "disabled")
	if got := f.post(t, reuseFindPath, reuseOneProj, http.StatusForbidden, nil); !strings.Contains(got, errCodeRevealDisabled) {
		t.Errorf("with reveal disabled = %s", got)
	}
}

func TestSecretReuseShare_KeepsEveryValue(t *testing.T) {
	f := newReuseFixture(t)
	ctx := context.Background()
	f.app(t, "builder", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.mgr.SetBuildEnabled(ctx, "builder", "STRIPE_KEY", true); err != nil {
		t.Fatal(err)
	}
	f.app(t, "locked", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.db.SetAppProtection(ctx, "locked", "frozen", "ops"); err != nil {
		t.Fatal(err)
	}
	apps := []string{"web", "api", "builder", "locked"}
	before := map[string]string{}
	for _, app := range apps {
		before[app] = f.effective(t, app)
	}
	out := f.share(t, false)
	for app, want := range map[string]string{"web": secretReuseMoved, "api": secretReuseMoved,
		"builder": secretReuseBlocked + ":" + store.SecretShareBuildTime, "locked": secretReuseBlocked + ":" + reuseReasonAppLocked} {
		if got := reuseStatus(out.Place.Rows, app); got != want {
			t.Errorf("%s = %q, want %q", app, got, want)
		}
	}
	for _, app := range apps {
		if got := f.effective(t, app); got != before[app] {
			t.Errorf("%s got another value", app)
		}
	}
	svc, err := f.db.GetDesiredService(ctx, "web")
	if err != nil || len(svc.SecretEnv) != 0 || svc.EnvDirty || svc.RestartNonce != "" {
		t.Errorf("web after the move = %+v, %v", svc, err)
	}
	pending, err := f.rt.computePendingChanges(ctx, *svc)
	if err != nil || pending.Pending {
		t.Errorf("web shows a waiting change: %+v, %v", pending, err)
	}
}

func TestSecretReuseShare_Refusals(t *testing.T) {
	t.Run("another app uses the name", func(t *testing.T) {
		f := newReuseFixture(t)
		f.app(t, "admin", map[string]string{"STRIPE_KEY": "a-value-of-its-own"})
		place := f.find(t)[0].Places[0]
		if place.Blocked != reuseReasonKeyInUse || !slices.Equal(place.BlockedBy, []string{"admin"}) {
			t.Fatalf("place = %+v", place)
		}
	})
	t.Run("new apps and changed plans", func(t *testing.T) {
		f := newReuseFixture(t)
		f.app(t, "worker", nil)
		group := f.find(t)[0]
		if !slices.Equal(group.Places[0].NewApps, []string{"worker"}) {
			t.Fatalf("new apps = %v", group.Places[0].NewApps)
		}
		req := apiclient.SecretReuseShareRequest{Group: group.ID, Project: "proj_1", To: apiclient.SecretReuseTarget{Kind: "project", ID: "proj_1"}}
		var plan apiclient.SecretReuseShareResult
		f.post(t, reuseSharePath, reuseBody(t, req), http.StatusOK, &plan)
		apply := false
		req.DryRun, req.PlanHash = &apply, plan.PlanHash
		if got := f.post(t, reuseSharePath, reuseBody(t, req), http.StatusConflict, nil); !strings.Contains(got, secretReuseCodeNewApps) {
			t.Errorf("without a confirmation = %s", got)
		}
		// The names stay, the value does not: the same plan must not run on it.
		for _, app := range []string{"web", "api"} {
			if err := f.mgr.SetValueGuarded(context.Background(), app, "STRIPE_KEY", reuseNewValue, true); err != nil {
				t.Fatal(err)
			}
		}
		req.AllowNewApps = true
		if got := f.post(t, reuseSharePath, reuseBody(t, req), http.StatusConflict, nil); !strings.Contains(got, secretReuseCodePlanChanged) {
			t.Errorf("after the value changed = %s", got)
		}
		if keys, err := f.db.ListProjectSecretEnvKeys(context.Background(), "proj_1"); err != nil || len(keys) != 0 {
			t.Errorf("a refused share left %v, %v", keys, err)
		}
	})
}

func (f *reuseFixture) protect(t *testing.T, app string) {
	t.Helper()
	ctx := context.Background()
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "live", Protected: true, CreatedAt: "2026-12-01T00:00:00Z",
		Kind: store.EnvironmentKindProduction, Scope: store.EnvironmentScopeProject}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetServiceEnvironment(ctx, app, "env_prod"); err != nil {
		t.Fatal(err)
	}
}

func TestSecretReuseShare_ProtectedEnvironment(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t)
	f.app(t, "third", map[string]string{"STRIPE_KEY": reusedValue})
	f.protect(t, "web")
	if got := reuseStatus(f.find(t)[0].Places[0].Rows, "web"); got != secretReuseBlocked+":"+store.SecretSharePendingOpen {
		t.Fatalf("without a live snapshot = %q", got)
	}
	svc, err := f.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// LOG_LEVEL is a change that still waits for its release and must stay one.
	if err := f.db.SaveAppliedConfig(ctx, store.AppliedConfig{ServiceName: "web",
		Release: application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce),
		EnvHashes: map[string]string{
			"STRIPE_KEY": store.HashEnvValue("web", "STRIPE_KEY", reusedValue),
			"LOG_LEVEL":  store.HashEnvValue("web", "LOG_LEVEL", "debug"),
		}, Fields: store.AppliedFields(*svc)}); err != nil {
		t.Fatal(err)
	}
	if got := reuseStatus(f.share(t, false).Place.Rows, "web"); got != secretReuseMoved {
		t.Fatalf("with a live snapshot = %q", got)
	}
	if svc, err = f.db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	pending, err := f.rt.computePendingChanges(ctx, *svc)
	if err != nil || len(pending.Changes) != 1 || !slices.Equal(pending.Changes[0].Keys, []string{"LOG_LEVEL"}) {
		t.Errorf("waiting changes = %+v, %v", pending, err)
	}
}

// failingMoveStore loses the connection for one app.
type failingMoveStore struct {
	*store.DB
	app string
}

func (s *failingMoveStore) MoveSecretToShared(ctx context.Context, m store.SecretShareMove) error {
	if m.App == s.app {
		return context.DeadlineExceeded
	}
	return s.DB.MoveSecretToShared(ctx, m)
}

func TestSecretReuseShare_SecondRunFinishes(t *testing.T) {
	f := newReuseFixture(t)
	f.rt.apps = &failingMoveStore{DB: f.db, app: "web"}
	out := f.share(t, false)
	if reuseStatus(out.Place.Rows, "api") != secretReuseMoved || reuseStatus(out.Place.Rows, "web") != secretReuseFailed+":"+reuseReasonError || !out.Place.Exists {
		t.Fatalf("first run = %+v", out.Place)
	}
	if f.effective(t, "web") != reusedValue || f.effective(t, "api") != reusedValue {
		t.Fatal("a half finished run changed a value")
	}
	f.rt.apps = f.db
	out = f.share(t, false)
	if reuseStatus(out.Place.Rows, "web") != secretReuseMoved || f.effective(t, "web") != reusedValue {
		t.Fatalf("second run = %+v", out.Place)
	}
	if groups := f.find(t); len(groups) != 0 {
		t.Errorf("groups after the second run = %+v", groups)
	}
}

// A preview declares the names of its app without values, so it takes the shared one.
func TestSecretReuseShare_ListsPreviews(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t)
	for name, label := range map[string]string{"web-pr-1": spec.NoSharedDatabaseEnvLabel, "web-pr-2": spec.NoSharedEnvLabel, "web-pr-3": ""} {
		f.app(t, name, nil)
		svc, err := f.db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		svc.SecretEnv = []store.SecretEnvRef{{Name: "STRIPE_KEY"}}
		if label != "" {
			svc.Labels = map[string]string{label: "true"}
		}
		if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.mgr.SetValueGuarded(ctx, "web-pr-3", "STRIPE_KEY", "its-own-preview-value", true); err != nil {
		t.Fatal(err)
	}
	f.rt.apps = &previewStore{DB: f.db}
	if got := f.find(t)[0].Places[0]; got.Blocked != "" || !slices.Equal(got.NewApps, []string{"web-pr-1"}) {
		t.Errorf("place = %+v, want only web-pr-1 as a new app", got)
	}
}

// previewStore calls every app with -pr- in its name a preview.
type previewStore struct{ *store.DB }

func (s *previewStore) IsPreviewService(_ context.Context, name string) (bool, error) {
	return strings.Contains(name, "-pr-"), nil
}

func TestSecretReuseShare_OpenRolloutKeepsTheCopy(t *testing.T) {
	f := newReuseFixture(t)
	f.app(t, "third", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.db.SaveAppliedConfig(context.Background(), store.AppliedConfig{ServiceName: "web", Release: "an-older-release",
		EnvHashes: map[string]string{"STRIPE_KEY": store.HashEnvValue("web", "STRIPE_KEY", reusedValue)}, Fields: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	if got := reuseStatus(f.share(t, false).Place.Rows, "web"); got != secretReuseBlocked+":"+store.SecretSharePendingOpen {
		t.Errorf("web = %q", got)
	}
}

// Another run may take the last own copy while this one still works on its plan.
type racingMoveStore struct{ *store.DB }

func (s *racingMoveStore) MoveSecretToShared(ctx context.Context, m store.SecretShareMove) error {
	if err := s.DB.MoveSecretToShared(ctx, m); err != nil {
		return err
	}
	return store.ErrSecretShareChanged
}

func TestSecretReuseShare_UndoKeepsTheLastCopy(t *testing.T) {
	f := newReuseFixture(t)
	f.rt.apps = &racingMoveStore{DB: f.db}
	if out := f.share(t, false); !out.Place.Exists || reuseStatus(out.Place.Rows, "web") != secretReuseKept+":"+reuseReasonChanged {
		t.Fatalf("place = %+v", out.Place)
	}
	for _, app := range []string{"web", "api"} {
		if f.effective(t, app) != reusedValue {
			t.Errorf("%s lost its value", app)
		}
	}
}

func TestSecretReuseReplace_NamesTheSharedCopy(t *testing.T) {
	f := newReuseFixture(t)
	f.rt.apps = &failingMoveStore{DB: f.db, app: "web"}
	f.share(t, false)
	f.rt.apps = f.db
	apply := false
	req := apiclient.SecretReuseReplaceRequest{Group: f.find(t)[0].ID, Project: "proj_1"}
	var out apiclient.SecretReuseReplaceResult
	f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusOK, &out)
	req.DryRun, req.Value, req.PlanHash = &apply, reuseNewValue, out.PlanHash
	f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusOK, &out)
	want := apiclient.SecretReuseTarget{Kind: "project", ID: "proj_1"}
	if len(out.Rows) != 2 || out.Rows[0].Status != secretReuseReplaced || out.Rows[1].Status != secretReuseKept ||
		out.Rows[1].Shared == nil || *out.Rows[1].Shared != want || out.Rows[1].SharedName != "shop" {
		t.Fatalf("rows = %+v", out.Rows)
	}
	if f.effective(t, "web") != reuseNewValue || f.effective(t, "api") != reusedValue {
		t.Error("only the app copy must change")
	}
}

func TestSecretReuseReplace(t *testing.T) {
	f := newReuseFixture(t)
	ctx := context.Background()
	f.app(t, "locked", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.mgr.SetLocked(ctx, "locked", "STRIPE_KEY", true); err != nil {
		t.Fatal(err)
	}
	f.protect(t, "api")
	req := apiclient.SecretReuseReplaceRequest{Group: f.find(t)[0].ID, Project: "proj_1"}
	var plan apiclient.SecretReuseReplaceResult
	f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusOK, &plan)
	if got := reuseStatus(plan.Rows, "locked"); got != secretReuseBlocked+":"+store.SecretShareLocked {
		t.Fatalf("locked = %q", got)
	}
	apply := false
	req.DryRun, req.Value, req.PlanHash = &apply, reuseNewValue, "not-the-plan"
	f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusConflict, nil)
	req.PlanHash, req.Value = plan.PlanHash, reusedValue
	f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusConflict, nil)
	if f.effective(t, "web") != reusedValue {
		t.Fatal("a refused replace changed a value")
	}
	req.Value = reuseNewValue
	raw := f.post(t, reuseSwapPath, reuseBody(t, req), http.StatusOK, &plan)
	for app, want := range map[string]string{"web": reuseNewValue, "api": reuseNewValue, "locked": reusedValue} {
		if f.effective(t, app) != want {
			t.Errorf("%s has the wrong value", app)
		}
	}
	i := slices.IndexFunc(plan.Rows, func(r apiclient.SecretReuseRow) bool { return r.App == "api" })
	svc, err := f.db.GetDesiredService(ctx, "api")
	if err != nil || i < 0 || !plan.Rows[i].NeedsApproval || svc.RestartNonce != "" {
		t.Errorf("the protected app = %+v, %v", plan.Rows, err)
	}
	if strings.Contains(raw+f.logs.String(), reuseNewValue) {
		t.Error("the new value left the server")
	}
}
