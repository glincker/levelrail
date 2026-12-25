package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const (
	refreshPath    = "/api/v1/databases/shop/branches/shop-staging/refresh"
	refreshStaging = "db-shop-staging"
)

// refreshFake is the Postgres side of a refresh: it records every container that was changed.
type refreshFake struct {
	mu       sync.Mutex
	clusters int
	schemaID int
	changed  map[string][]string
	maskErr  bool
	// loadErr fails the load into the branch; committed says whether its transaction went through anyway.
	loadErr   bool
	committed bool
	// onLoad runs while the branch is being loaded.
	onLoad func()
	// phoneIn adds an unmasked phone column to containers whose name starts with it.
	phoneIn string
}

func (f *refreshFake) SQL(_ context.Context, container, script string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasPrefix(script, "SELECT json_build_object"):
		phone := ""
		if f.phoneIn != "" && strings.HasPrefix(container, f.phoneIn) {
			phone = `,{"s":"public","t":"users","c":"phone","type":"text","kind":"r"}`
		}
		return `{"columns":[{"s":"public","t":"users","c":"email","type":"text","kind":"r"}` + phone + `],"matviews":[]}`, nil
	case script == clusterIDSQL:
		f.clusters++
		return strconv.Itoa(f.clusters) + "\n", nil
	case strings.HasSuffix(script, refreshSchemaIDSQL):
		return "1\n\n" + strconv.Itoa(f.schemaID) + "\n", nil
	case script == refreshEndSessionsSQL:
		return "0\n", nil
	}
	f.changed[container] = append(f.changed[container], "mask")
	if f.maskErr {
		return "", errors.New("duplicate key (email)=(real@person.test)")
	}
	return "levelrail_mask|0|3\n", nil
}

func (f *refreshFake) Dump(_ context.Context, _, container string, _ bool) (io.ReadCloser, string, error) {
	return io.NopCloser(strings.NewReader("dump of " + container)), "snapshot", nil
}

func (f *refreshFake) Restore(_ context.Context, _, container string, r io.Reader) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if container == refreshStaging && f.onLoad != nil {
		f.onLoad()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if container == refreshStaging && f.loadErr {
		if f.committed {
			f.schemaID++
		}
		return fmt.Errorf("restore: %w", &docker.ExecExitError{Container: container, ExitCode: 3, Stderr: "COPY users, line 1: real@person.test"})
	}
	f.schemaID++
	f.changed[container] = append(f.changed[container], string(body))
	return nil
}

type readyDeploys struct{ DeployStore }

func (readyDeploys) GetConditions(context.Context, string) ([]reconcile.Condition, error) {
	return []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}, nil
}

func newRefreshRouter(t *testing.T, mode string) (*Router, *store.DB, *http.Cookie, *refreshFake) {
	t.Helper()
	maskedRebuildPoll = time.Millisecond
	rt, db, _ := newBranchRouter(t, nil)
	cookie := loginTestSession(t, rt, db)
	f := &refreshFake{schemaID: 10, changed: map[string][]string{}}
	rt.databaseMasker = f
	rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
	rt.branchCloner = &routerBranchCloner{rt: rt, dumper: f, restorer: f}
	rt.deploys = readyDeploys{rt.deploys}
	ctx := context.Background()
	for _, n := range []string{"shop", "shop-staging"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "anonymized" {
		saveEmailRule(t, db, "shop")
	}
	if err := db.CreateDatabaseBranch(ctx, store.DatabaseBranch{ID: "b1", DatabaseName: "shop-staging", ParentName: "shop", RootName: "shop", Mode: mode, Source: "live",
		State: "ready", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie, f
}

// lastRefresh waits until the newest run ended and the refresher let go of it.
func lastRefresh(t *testing.T, rt *Router, db *store.DB) store.DatabaseBranchRefreshRun {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runs, err := db.ListDatabaseBranchRefreshRuns(context.Background(), "b1", 1)
		if err != nil {
			t.Fatal(err)
		}
		rt.branchRefresher.mu.Lock()
		busy := rt.branchRefresher.running
		rt.branchRefresher.mu.Unlock()
		if len(runs) == 1 && runs[0].Status != store.BranchRefreshRunning && busy == 0 {
			return runs[0]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the refresh did not end")
	return store.DatabaseBranchRefreshRun{}
}

func onlyStagingLeft(t *testing.T, db *store.DB) {
	t.Helper()
	rows, err := db.ListAllDatabaseBranches(context.Background())
	if err != nil || len(rows) != 1 || rows[0].DatabaseName != "shop-staging" || rows[0].State != "ready" {
		t.Fatalf("branches after the refresh = %+v %v, want only the ready staging branch", rows, err)
	}
}

func TestBranchRefresh_LoadsAMaskedCopyAndNeverTouchesTheParent(t *testing.T) {
	rt, db, cookie, f := newRefreshRouter(t, "anonymized")
	f.onLoad = func() {
		for _, c := range []struct{ method, path, body string }{
			{http.MethodPatch, "/api/v1/databases/shop/branches/shop-staging", `{"protected":true}`},
			{http.MethodPost, "/api/v1/databases/shop/branches/shop-staging/promote", `{"confirm":"shop-staging"}`},
			{http.MethodPost, "/api/v1/databases/shop/branches/shop-staging/reset", `{"confirm":"shop-staging"}`},
			{http.MethodDelete, "/api/v1/databases/shop/branches/shop-staging?confirm=shop-staging", ""},
		} {
			if rec := branchDo(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusConflict {
				t.Errorf("%s %s during the load = %d %s", c.method, c.path, rec.Code, rec.Body)
			}
		}
		rec := branchDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/shop/branches", "")
		if strings.Contains(rec.Body.String(), "refresh-") {
			t.Errorf("the temporary copy is listed: %s", rec.Body)
		}
	}
	if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("run without the branch name = %d", rec.Code)
	}
	if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", rec.Code, rec.Body)
	}
	if run := lastRefresh(t, rt, db); run.Status != store.BranchRefreshSucceeded || run.RulesetVersion != 1 {
		t.Fatalf("run = %+v", run)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.changed["db-shop"]) != 0 {
		t.Fatalf("the parent was changed: %v", f.changed["db-shop"])
	}
	loads := f.changed[refreshStaging]
	if len(loads) != 1 || !strings.Contains(loads[0], "dump of db-refresh-") {
		t.Fatalf("loads into the branch = %v, want one dump of the masked copy", loads)
	}
	for c, did := range f.changed {
		if strings.HasPrefix(c, "db-refresh-") && (len(did) < 2 || did[1] != "mask") {
			t.Fatalf("copy was not masked right after it was filled: %v", did)
		}
	}
	onlyStagingLeft(t, db)
	if b, err := db.GetDatabaseBranch(context.Background(), "shop-staging"); err != nil || b.RulesetVersion != 1 || !strings.HasPrefix(b.StateReason, "masked ") {
		t.Fatalf("branch = %+v %v", b, err)
	}
}

func TestBranchRefresh_FailuresKeepTheOldData(t *testing.T) {
	for _, tc := range []struct {
		name    string
		set     func(*refreshFake)
		status  string
		reason  string
		loadsTo int
		log     string
	}{
		{"masking fails", func(f *refreshFake) { f.maskErr = true }, store.BranchRefreshFailed, "kept its old data", 0, `step="make copy"`},
		{"load rolls back", func(f *refreshFake) { f.loadErr = true }, store.BranchRefreshFailed, "rolled back", 0, `step="load copy" exit_code=3`},
		{"answer lost after the commit", func(f *refreshFake) { f.loadErr, f.committed = true, true }, store.BranchRefreshSucceeded, "", 0, `step="load copy" exit_code=3`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, f := newRefreshRouter(t, "anonymized")
			tc.set(f)
			var logs bytes.Buffer
			rt.logger = slog.New(slog.NewTextHandler(&logs, nil))
			if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
				t.Fatalf("run = %d %s", rec.Code, rec.Body)
			}
			run := lastRefresh(t, rt, db)
			if run.Status != tc.status || !strings.Contains(run.Reason, tc.reason) || strings.Contains(run.Reason, "real@person") {
				t.Fatalf("run = %+v", run)
			}
			if out := logs.String(); !strings.Contains(out, tc.log) || strings.Contains(out, "real@person") {
				t.Fatalf("log = %s, want %s and no engine text", out, tc.log)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.changed[refreshStaging]) != tc.loadsTo || len(f.changed["db-shop"]) != 0 {
				t.Fatalf("changed = %v", f.changed)
			}
			onlyStagingLeft(t, db)
		})
	}
}

func TestBranchRefresh_RulesChangedMeanwhileAreNotSkipped(t *testing.T) {
	rt, db, cookie, f := newRefreshRouter(t, "full")
	// The tree gets its first rules while a full copy is being made, so loading that copy would skip them.
	rt.branchCloner = &routerBranchCloner{rt: rt, dumper: f, restorer: restoreHook{refreshFake: f, hook: func(container string) {
		if strings.HasPrefix(container, "db-refresh-") {
			saveEmailRule(t, db, "shop")
		}
	}}}
	if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", rec.Code, rec.Body)
	}
	if run := lastRefresh(t, rt, db); run.Status != store.BranchRefreshSkipped || !strings.Contains(run.Reason, "masking rules") {
		t.Fatalf("run = %+v", run)
	}
	if len(f.changed[refreshStaging]) != 0 {
		t.Fatalf("unmasked data was loaded: %v", f.changed)
	}
	onlyStagingLeft(t, db)
}

type restoreHook struct {
	*refreshFake
	hook func(container string)
}

func (h restoreHook) Restore(ctx context.Context, engine, container string, r io.Reader) error {
	h.hook(container)
	return h.refreshFake.Restore(ctx, engine, container, r)
}

func TestBranchRefresh_RefusedBranches(t *testing.T) {
	ctx := context.Background()
	environment := func(t *testing.T, db *store.DB) {
		t.Helper()
		if err := errors.Join(
			db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-01-01T00:00:00Z"}),
			db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "live", Kind: store.EnvironmentKindProduction, CreatedAt: "2026-01-01T00:00:00Z"}),
			db.SetDatabaseEnvironment(ctx, "shop-staging", "env-prod"),
		); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, mode, reason string
		set                func(*testing.T, *store.DB)
	}{
		{"protected", "anonymized", "protected", func(t *testing.T, db *store.DB) {
			t.Helper()
			if err := db.SetDatabaseBranchProtected(ctx, "b1", false, true, "2026-01-01T00:00:00Z"); err != nil {
				t.Fatal(err)
			}
		}},
		{"production", "anonymized", "production", environment},
		{"full copy of a masked tree", "full", "full copy", func(t *testing.T, db *store.DB) { t.Helper(); saveEmailRule(t, db, "shop") }},
		{"schema only", "schema", "only full and anonymized", func(*testing.T, *store.DB) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, f := newRefreshRouter(t, tc.mode)
			tc.set(t, db)
			for _, c := range []struct{ method, path, body string }{
				{http.MethodPost, refreshPath + "/run", `{"confirm":"shop-staging"}`},
				{http.MethodPut, refreshPath, `{"cron":"0 3 * * *","confirm":"shop-staging"}`},
			} {
				if rec := branchDo(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.reason) {
					t.Errorf("%s = %d %s, want 409 with %q", c.method, rec.Code, rec.Body, tc.reason)
				}
			}
			if rec := branchDo(t, rt, cookie, http.MethodGet, refreshPath, ""); !strings.Contains(rec.Body.String(), `"available":false`) {
				t.Errorf("get = %s", rec.Body)
			}
			if len(f.changed) != 0 {
				t.Errorf("a refused refresh changed %v", f.changed)
			}
		})
	}
}

func TestBranchRefresh_WhoMaySchedule(t *testing.T) {
	rt, db, cookie, _ := newRefreshRouter(t, "anonymized")
	body := `{"cron":"0 3 * * *","confirm":"shop-staging"}`
	noParent := newBranchTokenWith(t, db, "tok-noparent", []string{AbilityRead},
		stmtDoc("Allow", `"db:admin"`, `"database:shop-staging"`), stmtDoc("Allow", `"db:write"`, `"database:shop"`))
	parentDenied := newBranchTokenWith(t, db, "tok-denied", []string{AbilityRoot}, stmtDoc("Deny", `"db:admin"`, `"database:shop"`))
	for name, plain := range map[string]string{"no admin on the parent": noParent, "denied on the parent": parentDenied} {
		if code := branchTokenDo(rt, plain, http.MethodPut, refreshPath, body); !denied(code) {
			t.Errorf("schedule with %s = %d", name, code)
		}
		if code := branchTokenDo(rt, plain, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); !denied(code) {
			t.Errorf("run with %s = %d", name, code)
		}
	}
	owner := storeUserWithAbilitiesForTest(t, db, "agent-owner@example.com", []string{AbilityRoot})
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("refresh-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if code := branchTokenDo(rt, "refresh-agent", http.MethodPut, refreshPath, body); !denied(code) {
		t.Errorf("schedule by an agent = %d", code)
	}
	for _, bad := range []string{`{"cron":"0 3 * * *"}`, `{"cron":"nope","confirm":"shop-staging"}`, `{"cron":"* * * * *","confirm":"shop-staging"}`, `{"cron":"0 3 * * *","timezone":"Mars/Base","confirm":"shop-staging"}`} {
		if rec := branchDo(t, rt, cookie, http.MethodPut, refreshPath, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("schedule %s = %d", bad, rec.Code)
		}
	}
	rec := branchDo(t, rt, cookie, http.MethodPut, refreshPath, body)
	var got branchRefreshResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || !got.Available || !got.Masked || got.Schedule == nil || got.Schedule.NextRunAt == nil {
		t.Fatalf("schedule = %d %s %v", rec.Code, rec.Body, err)
	}
	if rec := branchDo(t, rt, cookie, http.MethodPut, refreshPath, `{"enabled":false}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), branchRefreshPausedByHand) {
		t.Fatalf("pause = %d %s", rec.Code, rec.Body)
	}
	if rec := branchDo(t, rt, cookie, http.MethodDelete, refreshPath, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := branchDo(t, rt, cookie, http.MethodDelete, refreshPath, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete again = %d", rec.Code)
	}
}

func TestBranchRefresh_ScheduleRechecksItsCreatorAndSurvivesARestart(t *testing.T) {
	rt, db, cookie, f := newRefreshRouter(t, "anonymized")
	ctx := context.Background()
	owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRoot})
	due := func(userID string) {
		t.Helper()
		if err := db.DeleteDatabaseBranchRefresh(ctx, "b1"); err != nil && !errors.Is(err, store.ErrBranchRefreshNotFound) {
			t.Fatal(err)
		}
		if _, err := db.SaveDatabaseBranchRefresh(ctx, store.DatabaseBranchRefresh{BranchID: "b1", PrincipalType: store.PrincipalTypeUser, PrincipalID: userID,
			Cron: "* * * * *", Timezone: "UTC", Enabled: true, LastDue: time.Now().Add(-2 * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	tick := func() store.DatabaseBranchRefreshRun {
		t.Helper()
		var wg sync.WaitGroup
		if err := rt.branchRefresher.tick(ctx, rt, db, time.Now(), &wg); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		return lastRefresh(t, rt, db)
	}

	due("ghost")
	if run := tick(); run.Status != store.BranchRefreshSkipped || !strings.Contains(run.Reason, "no longer exists") || len(f.changed) != 0 {
		t.Fatalf("run of a deleted creator = %+v, changed %v", run, f.changed)
	}
	if s, err := db.GetDatabaseBranchRefresh(ctx, "b1"); err != nil || s.Enabled || s.PausedReason == "" {
		t.Fatalf("schedule of a deleted creator = %+v %v, want paused", s, err)
	}

	// A previous process died during a refresh and left its run and its copy. A user's own database with a similar name stays.
	now := time.Now().UTC().Format(time.RFC3339)
	for name, ref := range map[string]string{"refresh-0123456789ab": refreshCopyRef + "b1", "refresh-ba9876543210": ""} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateDatabaseBranch(ctx, store.DatabaseBranch{ID: "id-" + name, DatabaseName: name, ParentName: "shop", RootName: "shop", Mode: "full", Source: "live", SourceRef: ref, State: "cloning", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := db.ClaimDatabaseBranchRefreshRun(ctx, store.DatabaseBranchRefreshRun{BranchID: "b1", StartedBy: store.BranchRefreshByHand, DueAt: time.Now(), StartedAt: time.Now(), Status: store.BranchRefreshRunning}, 20); err != nil {
		t.Fatal(err)
	}
	due(owner.ID)
	if run := tick(); run.Status != store.BranchRefreshSucceeded || run.StartedBy != store.BranchRefreshBySchedule {
		t.Fatalf("scheduled run = %+v", run)
	}
	if _, err := db.GetDesiredDatabase(ctx, "refresh-0123456789ab"); !errors.Is(err, store.ErrDatabaseNotFound) {
		t.Errorf("the leftover copy is still there: %v", err)
	}
	if _, err := db.GetDesiredDatabase(ctx, "refresh-ba9876543210"); err != nil {
		t.Errorf("a database that is not ours was dropped: %v", err)
	}

	if rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/shop/branches/shop-staging/reset", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body)
	}
	if s, err := db.GetDatabaseBranchRefresh(ctx, "b1"); err != nil || !s.Enabled || s.PrincipalID != owner.ID {
		t.Errorf("schedule after a reset = %+v %v, want it kept", s, err)
	}
}

func seedRefreshEnvironments(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := errors.Join(
		db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-01-01T00:00:00Z"}),
		db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "live", Kind: store.EnvironmentKindProduction, CreatedAt: "2026-01-01T00:00:00Z"}),
		db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}),
		db.SaveDesiredService(ctx, store.DesiredService{Name: "linked", Image: "img:1", Port: 80}),
		db.UpdateServiceDatabaseAttachment(ctx, "linked", &store.DatabaseAttachment{DatabaseName: "shop-staging", EnvVar: "DATABASE_URL", Field: "url"}),
	); err != nil {
		t.Fatal(err)
	}
}

func TestBranchRefresh_LinksAndMovesWaitForTheLoad(t *testing.T) {
	rt, db, cookie, f := newRefreshRouter(t, "full")
	seedRefreshEnvironments(t, db)
	changes := []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/apps/web/database", `{"database_name":"shop-staging"}`},
		{http.MethodPost, "/api/v1/apps/web/connections", `{"database":"shop-staging","env_var":"STAGING_URL"}`},
		{http.MethodPut, "/api/v1/apps/linked/environment", `{"environment_id":"env-prod"}`},
		{http.MethodPut, "/api/v1/databases/shop-staging/environment", `{"environment_id":"env-prod"}`},
	}
	f.onLoad = func() {
		for _, c := range changes {
			if rec := branchDo(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusConflict {
				t.Errorf("%s %s during the load = %d %s", c.method, c.path, rec.Code, rec.Body)
			}
		}
		var no *deployApprovalDecisionError
		if _, err := rt.applyMoveApproval(context.Background(), store.DeployApproval{Action: store.DeployApprovalActionMoveDatabase, ServiceName: "shop-staging", Image: "env-prod"}); !errors.As(err, &no) || no.status != http.StatusConflict {
			t.Errorf("approved move during the load = %v", err)
		}
	}
	if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", rec.Code, rec.Body)
	}
	if run := lastRefresh(t, rt, db); run.Status != store.BranchRefreshSucceeded {
		t.Fatalf("run = %+v", run)
	}
	for _, c := range changes {
		if rec := branchDo(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusOK {
			t.Errorf("%s %s after the load = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

// accessHook runs a change after the last full check of a refresh and before it holds the branch.
type accessHook struct {
	*store.DB
	hook func()
}

func (h accessHook) ListDatabaseAccessUsers(ctx context.Context, database, kind string) ([]store.DatabaseAccessUser, error) {
	h.hook()
	return h.DB.ListDatabaseAccessUsers(ctx, database, kind)
}

func TestBranchRefresh_ProductionIsCheckedAgainOnceTheBranchIsHeld(t *testing.T) {
	for name, change := range map[string]func(*store.DB) error{
		"branch moved to production": func(db *store.DB) error {
			return db.SetDatabaseEnvironment(context.Background(), "shop-staging", "env-prod")
		},
		"linked app moved to production": func(db *store.DB) error {
			return db.SetServiceEnvironment(context.Background(), "linked", "env-prod")
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie, f := newRefreshRouter(t, "full")
			seedRefreshEnvironments(t, db)
			rt.dbAccess = accessHook{DB: db, hook: func() {
				if err := change(db); err != nil {
					t.Error(err)
				}
			}}
			if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
				t.Fatalf("run = %d %s", rec.Code, rec.Body)
			}
			if run := lastRefresh(t, rt, db); run.Status != store.BranchRefreshSkipped || !strings.Contains(run.Reason, "production") {
				t.Fatalf("run = %+v", run)
			}
			if len(f.changed[refreshStaging]) != 0 {
				t.Fatalf("a production branch was loaded: %v", f.changed)
			}
		})
	}
}

func TestBranchRefresh_WorkFileIsUnlinkedAndItsOwnDiskIsChecked(t *testing.T) {
	rt, db, cookie, f := newRefreshRouter(t, "full")
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("APP_DATA_DIR", "")
	loaded := false
	f.onLoad = func() {
		loaded = true
		if left, err := filepath.Glob(filepath.Join(dir, "branch-refresh-*")); err != nil || len(left) != 0 {
			t.Errorf("the dump is still on disk during the load: %v %v", left, err)
		}
	}
	run := func() store.DatabaseBranchRefreshRun {
		t.Helper()
		if rec := branchDo(t, rt, cookie, http.MethodPost, refreshPath+"/run", `{"confirm":"shop-staging"}`); rec.Code != http.StatusAccepted {
			t.Fatalf("run = %d %s", rec.Code, rec.Body)
		}
		return lastRefresh(t, rt, db)
	}
	if got := run(); got.Status != store.BranchRefreshSucceeded || !loaded {
		t.Fatalf("run = %+v, loaded %v", got, loaded)
	}
	// More than any disk has free, so only a check of the temp directory can refuse this run.
	t.Setenv("APP_MIN_BACKUP_DISK_MB", "1000000000000")
	loaded = false
	if got := run(); got.Status != store.BranchRefreshFailed || !strings.Contains(got.Reason, "free disk") || loaded {
		t.Fatalf("run on a full temp disk = %+v, loaded %v", got, loaded)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left in the temp directory: %v %v", left, err)
	}
}

func TestBranchRefresh_NewUnmaskedColumnPausesTheSchedule(t *testing.T) {
	for name, phoneIn := range map[string]string{
		"column is in the parent":             "db-",
		"column came while the copy was made": "db-refresh-",
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie, f := newRefreshRouter(t, "anonymized")
			ctx := context.Background()
			save := func() {
				t.Helper()
				if rec := branchDo(t, rt, cookie, http.MethodPut, refreshPath, `{"cron":"0 * * * *","confirm":"shop-staging"}`); rec.Code != http.StatusOK {
					t.Fatalf("schedule = %d %s", rec.Code, rec.Body)
				}
			}
			hour := time.Now().UTC().Truncate(time.Hour)
			tick := func(hours int) store.DatabaseBranchRefreshRun {
				t.Helper()
				var wg sync.WaitGroup
				if err := rt.branchRefresher.tick(ctx, rt, db, hour.Add(time.Duration(hours)*time.Hour+time.Second), &wg); err != nil {
					t.Fatal(err)
				}
				wg.Wait()
				return lastRefresh(t, rt, db)
			}
			save()
			f.phoneIn = phoneIn
			if run := tick(1); run.Status != store.BranchRefreshSkipped || run.Reason != branchRefreshWhyColumns {
				t.Fatalf("run = %+v", run)
			}
			if len(f.changed[refreshStaging]) != 0 {
				t.Fatalf("an unmasked new column was loaded: %v", f.changed)
			}
			var got branchRefreshResource
			rec := branchDo(t, rt, cookie, http.MethodGet, refreshPath, "")
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Schedule == nil || got.Schedule.Enabled ||
				got.Schedule.PausedReason != branchRefreshWhyColumns || len(got.Schedule.NewColumns) != 1 || got.Schedule.NewColumns[0] != "public.users.phone" {
				t.Fatalf("schedule = %s %v, want paused with the new column", rec.Body, err)
			}
			onlyStagingLeft(t, db)

			// Saving the schedule again accepts the columns the parent has now.
			f.phoneIn = "db-"
			save()
			if run := tick(2); run.Status != store.BranchRefreshSucceeded {
				t.Fatalf("run after the column was accepted = %+v", run)
			}
			if s, err := db.GetDatabaseBranchRefresh(ctx, "b1"); err != nil || !s.Enabled || len(s.NewColumns) != 0 {
				t.Fatalf("schedule = %+v %v", s, err)
			}
		})
	}
}
