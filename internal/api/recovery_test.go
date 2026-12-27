package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

func recoveryMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func getRecoveryForTest(t *testing.T, rt *Router, cookie *http.Cookie, query string) recoveryResource {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/recovery"+query, ""))
	var res recoveryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("GET recovery%s = %d %s (%v)", query, rec.Code, rec.Body.String(), err)
	}
	return res
}

func recoveryKindForTest(t *testing.T, res recoveryResource, kind string) recoveryKindResource {
	t.Helper()
	i := slices.IndexFunc(res.Kinds, func(k recoveryKindResource) bool { return k.Kind == kind })
	if i < 0 {
		t.Fatalf("kind %s is missing from %+v", kind, res.Kinds)
	}
	return res.Kinds[i]
}

func seedBackupForRecovery(t *testing.T, db *store.DB, database, id, status string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	recoveryMust(t, db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: database, TargetID: "bkt_test1", StartedAt: at.Format(time.RFC3339)}))
	recoveryMust(t, db.FinishBackupHistory(ctx, id, status, 0, "", "bucket unreachable", at.Format(time.RFC3339)))
}

func seedFailedJobForRecovery(t *testing.T, db *store.DB, app, id string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	recoveryMust(t, db.SaveScheduledTask(ctx, store.ScheduledTask{ID: id, ServiceName: app, Name: id, Command: []string{"sync"}, Schedule: "@daily", Enabled: true}))
	run := store.ScheduledTaskRun{ID: "run_" + id, TaskID: id, ServiceName: app, Trigger: "schedule", Status: "running", StartedAt: at}
	recoveryMust(t, db.CreateScheduledTaskRun(ctx, run))
	run.Status, run.FinishedAt, run.Message = store.ScheduledTaskStatusFailed, &at, "exit 1"
	recoveryMust(t, db.FinishScheduledTaskRun(ctx, run))
}

func seedFailedRunForRecovery(t *testing.T, db *store.DB, app, yaml string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	p, err := db.SavePipeline(ctx, store.Pipeline{ID: "pl_" + app, AppName: app, Name: "ci", YAML: yaml, Enabled: true, CreatedAt: at, UpdatedAt: at})
	recoveryMust(t, err)
	run, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "prun_" + app, PipelineID: p.ID, AppName: app, TriggerKind: pipeline.TriggerManual, Ref: "main", Definition: yaml, CreatedAt: at})
	recoveryMust(t, err)
	recoveryMust(t, db.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusFailed, "registry down", &at, &at))
}

func wireRecoveryForTest(rt *Router, db *store.DB) {
	WithBackupRunner(newFakeBackupRunner())(rt)
	WithScheduledTaskRunner(newFakeScheduledTaskRunner())(rt)
	WithFunctionTriggers(db, functions.TriggerConfigFromEnv(func(string) (string, bool) { return "", false }), nil)(rt)
}

// recoveryRouterForTest has one failure of each kind, an hour old.
func recoveryRouterForTest(t *testing.T) (*Router, *store.DB, *http.Cookie, time.Time) {
	t.Helper()
	ctx := context.Background()
	rt, db, _ := newPipelineRouter(t)
	wireRecoveryForTest(rt, db)
	rt.SetEventWebhooks(eventhook.NewService(eventhook.Deps{Store: db, Secrets: &exportTestSecrets{m: map[string]string{}}, Brand: "plat"}))
	cookie := loginTestSession(t, rt, db)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)

	seedScheduledTaskApp(t, db, "web")
	recoveryMust(t, db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://example.test/org/web.git", Branch: "main", BuildType: "dockerfile"}))
	seedDatabase(t, db, "main")
	seedBackupTargetForAPI(t, db)
	seedBackupForRecovery(t, db, "main", "bkp_1", store.BackupStatusFailed, at)
	seedFailedJobForRecovery(t, db, "web", "job_1", at)
	seedFailedRunForRecovery(t, db, "web", apiPipelineYAML, at)

	recoveryMust(t, db.EnqueueFunctionInvocation(ctx, store.FunctionInvocation{ID: "inv_1", Function: "web", Source: "api", Method: "POST", Path: "/", MaxAttempts: 1, NextAttemptAt: at, CreatedAt: at}, 10))
	recoveryMust(t, db.SettleFunctionInvocation(ctx, "inv_1", store.FunctionInvocationDead, at, 503, "no answer", at))
	stamp := store.FormatAuditTime(at)
	recoveryMust(t, db.SaveEventWebhook(ctx, store.EventWebhook{ID: "whk_1", Name: "siem", URL: "https://203.0.113.9/hook", Enabled: true, Events: []string{"apps.*"}, CreatedAt: stamp, UpdatedAt: stamp}))
	recoveryMust(t, db.SaveEventDelivery(ctx, store.EventWebhookDelivery{ID: "dlv_1", WebhookID: "whk_1", EventID: "evt_1", EventType: "apps.deploy", Payload: "{}", State: store.EventDeliveryDead,
		LastError: "timeout", NextAttemptAt: stamp, CreatedAt: stamp, UpdatedAt: stamp}))
	return rt, db, cookie, at
}

func TestRecovery_ListsEachKindOnce(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	want := map[string]struct {
		id      string
		effects []string
	}{
		recoveryKindBackup:   {"bkp_1", []string{}},
		recoveryKindJob:      {"job_1", []string{recoveryRunsCommand}},
		recoveryKindFunction: {"inv_1", []string{recoverySendsCall}},
		recoveryKindWebhook:  {"dlv_1", []string{recoverySendsCall}},
		recoveryKindPipeline: {"prun_web", []string{recoveryRunsCommand}},
		recoveryKindDeploy:   {"dep_web", []string{recoveryDeploys}},
	}
	seedDeployForRecovery(t, db, "dep_web", store.DeployAttemptStatusFailed, "failed to push image", at)
	res := getRecoveryForTest(t, rt, cookie, "")
	if len(res.Kinds) != len(recoveryKinds) || res.Failed != len(want) || res.CanRerun != len(want) || res.NeedsPick != 0 || len(res.NotChecked) != 0 {
		t.Fatalf("totals = %+v", res)
	}
	for i, kind := range recoveryKinds {
		k := res.Kinds[i]
		if kind == recoveryKindControlPlane || kind == recoveryKindMail {
			if k.Kind != kind || k.State != recoveryStateOff || len(k.Items) != 0 {
				t.Fatalf("kind %d = %+v, want %s off", i, k, kind)
			}
			continue
		}
		if k.Kind != kind || k.State != recoveryStateOK || k.More || len(k.Items) != 1 {
			t.Fatalf("kind %d = %+v, want one %s", i, k, kind)
		}
		it := k.Items[0]
		if it.ID != want[kind].id || !it.CanRerun || it.Failures != 1 || it.Failure == "" || !it.FailedAt.Equal(at) || !slices.Equal(it.SideEffects, want[kind].effects) {
			t.Errorf("%s item = %+v", kind, it)
		}
	}

	// An earlier failure joins the same row, a later success says there is nothing to do.
	seedBackupForRecovery(t, db, "main", "bkp_0", store.BackupStatusFailed, at.Add(-time.Minute))
	seedBackupForRecovery(t, db, "main", "bkp_2", store.BackupStatusSucceeded, at.Add(time.Minute))
	b := recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?kind=backup"), recoveryKindBackup)
	if len(b.Items) != 1 || b.Items[0].Failures != 2 || b.Items[0].CanRerun || b.Items[0].Blocked != recoverySucceededSince {
		t.Errorf("backup after a success = %+v", b)
	}
}

func TestRecovery_Window(t *testing.T) {
	rt, _, cookie, _ := recoveryRouterForTest(t)
	for query, want := range map[string]int{"?since=2h": 5, "?since=30m": 0, "?since=3d&until=2h": 0, "?since=2h&app=web": 3, "?since=2h&kind=job,backup": 2} {
		if res := getRecoveryForTest(t, rt, cookie, query); res.Failed != want {
			t.Errorf("%s lists %d failures, want %d", query, res.Failed, want)
		}
	}
	for _, query := range []string{"?since=soon", "?since=1h&until=2h", "?since=31d", "?kind=nope"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/recovery"+query, ""))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", query, rec.Code)
		}
	}
}

type unreadableBackupHistory struct {
	BackupHistoryStore
	recoveryReader
}

func (unreadableBackupHistory) BackupOwnersSince(context.Context, time.Time) (apps, databases []string, err error) {
	return nil, nil, errors.New("disk gone")
}

func TestRecovery_UnreadableKindIsNamed(t *testing.T) {
	rt, db, cookie, _ := recoveryRouterForTest(t)
	rt.backupHistory = unreadableBackupHistory{BackupHistoryStore: db, recoveryReader: db}
	res := getRecoveryForTest(t, rt, cookie, "")
	if k := recoveryKindForTest(t, res, recoveryKindBackup); k.State != recoveryStateNotChecked || k.Note == "" {
		t.Errorf("backup = %+v, want not_checked with a note", k)
	}
	if !slices.Equal(res.NotChecked, []string{recoveryKindBackup}) || res.Failed != 4 {
		t.Errorf("not checked = %v, failed = %d", res.NotChecked, res.Failed)
	}
}

func TestRecovery_OtherTeamSeesNothing(t *testing.T) {
	f := newTeamFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	wireRecoveryForTest(f.rt, f.db)
	seedBackupTargetForAPI(t, f.db)
	// Team A's run deploys to team B's app: the target is counted, never named.
	deploys := "version: 1\nname: ci\njobs:\n  d:\n    steps:\n      - uses: deploy\n        with: { service: " + appB + ", image: nginx }\n"
	for _, s := range []struct{ app, database, yaml string }{{appA, dbA, deploys}, {appB, dbB, apiPipelineYAML}} {
		seedBackupForRecovery(t, f.db, s.database, "bkp_"+s.app, store.BackupStatusFailed, at)
		seedFailedJobForRecovery(t, f.db, s.app, "job_"+s.app, at)
		seedFailedRunForRecovery(t, f.db, s.app, s.yaml, at)
	}
	for _, role := range allTeamRoles {
		res := getRecoveryForTest(t, f.rt, f.cookies[role], "")
		if k := recoveryKindForTest(t, res, recoveryKindFunction); k.State != recoveryStateNoAccess || len(k.Items) != 0 {
			t.Errorf("%s functions = %+v, want no_access", role, k)
		}
		for kind, id := range map[string]string{recoveryKindBackup: "bkp_" + appA, recoveryKindJob: "job_" + appA, recoveryKindPipeline: "prun_" + appA} {
			k := recoveryKindForTest(t, res, kind)
			if len(k.Items) != 1 || k.Items[0].ID != id {
				t.Errorf("%s sees %s = %+v, want only %s", role, kind, k.Items, id)
				continue
			}
			if role == store.TeamRoleViewer && (k.Items[0].CanRerun || k.Items[0].Blocked != recoveryNoPermission) {
				t.Errorf("viewer may rerun %s: %+v", kind, k.Items[0])
			}
		}
		if body, err := json.Marshal(res); err != nil || strings.Contains(string(body), appB) {
			t.Errorf("%s is shown the other team's app (%v): %s", role, err, body)
		}
	}
}

func seedPipelineRunForRecovery(t *testing.T, db *store.DB, app, id, ref, status string, created, finished time.Time) {
	t.Helper()
	ctx := context.Background()
	_, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: "pl_" + app, AppName: app, TriggerKind: pipeline.TriggerManual, Ref: ref, Definition: apiPipelineYAML, CreatedAt: created})
	recoveryMust(t, err)
	recoveryMust(t, db.SetPipelineRunStatus(ctx, id, status, "", &created, &finished))
}

func TestRecovery_PipelineWindowAndLaterRuns(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	byRef := func() map[string]recoveryItem {
		out := map[string]recoveryItem{}
		for _, it := range recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?since=2h&kind=pipeline"), recoveryKindPipeline).Items {
			out[it.ID] = it
		}
		return out
	}
	// A rerun of an old run keeps its creation time and fails inside the window.
	seedPipelineRunForRecovery(t, db, "web", "prun_old", "release", store.PipelineStatusFailed, at.Add(-240*time.Hour), at)
	// The success on main is followed by many runs on other branches.
	seedPipelineRunForRecovery(t, db, "web", "prun_ok", "main", store.PipelineStatusSucceeded, at.Add(time.Minute), at.Add(time.Minute))
	for i := range 60 {
		seedPipelineRunForRecovery(t, db, "web", "prun_other_"+strconv.Itoa(i), "topic", store.PipelineStatusSucceeded, at.Add(2*time.Minute), at.Add(2*time.Minute))
	}
	got := byRef()
	if len(got) != 2 || !got["prun_old"].CanRerun || got["prun_web"].Blocked != recoverySucceededSince {
		t.Errorf("items = %+v", got)
	}
}

func TestRecovery_DeadDeliveryBehindManyNewer(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	stamp := store.FormatAuditTime(at.Add(time.Minute))
	for i := range 501 {
		id := strconv.Itoa(i)
		recoveryMust(t, db.SaveEventDelivery(context.Background(), store.EventWebhookDelivery{ID: "dlv_ok_" + id, WebhookID: "whk_1", EventID: "evt_ok_" + id, EventType: "apps.deploy",
			Payload: "{}", State: store.EventDeliveryDelivered, NextAttemptAt: stamp, CreatedAt: stamp, UpdatedAt: stamp}))
	}
	k := recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?kind=webhook"), recoveryKindWebhook)
	if len(k.Items) != 1 || k.Items[0].ID != "dlv_1" || k.More {
		t.Errorf("webhooks = %+v", k)
	}
}

func TestRecovery_JobSuccessBehindSkip(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	ctx := context.Background()
	ok := at.Add(10 * time.Minute)
	run := store.ScheduledTaskRun{ID: "run_ok", TaskID: "job_1", ServiceName: "web", Trigger: "schedule", Status: store.ScheduledTaskStatusRunning, StartedAt: ok}
	recoveryMust(t, db.CreateScheduledTaskRun(ctx, run))
	run.Status, run.FinishedAt = store.ScheduledTaskStatusSuccess, &ok
	recoveryMust(t, db.FinishScheduledTaskRun(ctx, run))
	recoveryMust(t, db.RecordScheduledTaskRun(ctx, "job_1", ok.Add(time.Minute), store.ScheduledTaskStatusSkippedFreeze, ""))
	k := recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?kind=job"), recoveryKindJob)
	if len(k.Items) != 1 || k.Items[0].Blocked != recoverySucceededSince {
		t.Errorf("job = %+v, want succeeded_since", k.Items)
	}
}

func TestRecovery_HiddenAppIsLikeNone(t *testing.T) {
	f := newTeamFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	wireRecoveryForTest(f.rt, f.db)
	seedFailedRunForRecovery(t, f.db, appA, apiPipelineYAML, at)
	seedFailedRunForRecovery(t, f.db, appB, apiPipelineYAML, at)
	for i := range recoveryItemsMax + 1 {
		n := strconv.Itoa(i)
		seedPipelineRunForRecovery(t, f.db, appB, "prun_b_"+n, "branch-"+n, store.PipelineStatusFailed, at, at.Add(time.Minute))
	}
	cookie := f.cookies[store.TeamRoleDeveloper]
	if k := recoveryKindForTest(t, getRecoveryForTest(t, f.rt, cookie, ""), recoveryKindPipeline); len(k.Items) != 1 || k.More {
		t.Errorf("own list is changed by the other team's failures: %+v", k)
	}
	for _, app := range []string{appB, "no-such-app"} {
		for _, k := range getRecoveryForTest(t, f.rt, cookie, "?app="+app).Kinds {
			if len(k.Items) != 0 || k.More {
				t.Errorf("app %s: %+v, want an empty list without more", app, k)
			}
		}
	}
}

func TestRecovery_ProtectedEnvironment(t *testing.T) {
	f := newTeamFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	wireRecoveryForTest(f.rt, f.db)
	seedFailedRunForRecovery(t, f.db, appA, apiPipelineYAML, at)
	recoveryMust(t, f.db.SetEnvironmentProtected(context.Background(), envA, true))
	for role, want := range map[string]string{store.TeamRoleOwner: "", store.TeamRoleDeveloper: recoveryProtected, store.TeamRoleViewer: recoveryNoPermission} {
		k := recoveryKindForTest(t, getRecoveryForTest(t, f.rt, f.cookies[role], "?kind=pipeline"), recoveryKindPipeline)
		if len(k.Items) != 1 || k.Items[0].Blocked != want || k.Items[0].CanRerun != (want == "") {
			t.Errorf("%s = %+v, want blocked %q", role, k.Items, want)
		}
	}
}

func TestRecovery_WebhooksNeedRoot(t *testing.T) {
	rt, db, _, _ := recoveryRouterForTest(t)
	u := storeUserWithAbilitiesForTest(t, db, "deployer@recovery.test", []string{AbilityRead, AbilityDeploy})
	res := getRecoveryForTest(t, rt, sessionCookieForTest(t, rt, u.ID), "")
	if k := recoveryKindForTest(t, res, recoveryKindWebhook); k.State != recoveryStateNoAccess || len(k.Items) != 0 {
		t.Errorf("webhooks = %+v, want no_access", k)
	}
}

func TestRecovery_HiddenBackupTargetIsUnavailable(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	recoveryMust(t, db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_builtin", Name: "builtin", Provider: store.ProviderBuiltin, Bucket: "b", CreatedAt: "2026-08-14T00:00:00Z"}))
	seedDatabase(t, db, "other")
	recoveryMust(t, db.StartBackupHistory(context.Background(), store.BackupHistory{ID: "bkp_h", DatabaseName: "other", TargetID: "bkt_builtin", StartedAt: at.Format(time.RFC3339)}))
	recoveryMust(t, db.FinishBackupHistory(context.Background(), "bkp_h", store.BackupStatusFailed, 0, "", "gone", at.Format(time.RFC3339)))
	for _, it := range recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?kind=backup"), recoveryKindBackup).Items {
		if (it.Database == "other") != (it.Blocked == recoveryUnavailable) {
			t.Errorf("backup of %s = %+v", it.Database, it)
		}
	}
}

func TestRecovery_DeployingRunNeedsPick(t *testing.T) {
	rt, db, cookie, at := recoveryRouterForTest(t)
	const listens = "version: 1\nname: ship\non:\n  pipeline: { pipelines: [ci] }\njobs:\n  d:\n    steps:\n      - uses: deploy\n        with: { image: nginx }\n"
	_, err := db.SavePipeline(context.Background(), store.Pipeline{ID: "pl_ship", AppName: "web", Name: "ship", YAML: listens, Enabled: true, CreatedAt: at, UpdatedAt: at})
	recoveryMust(t, err)
	res := getRecoveryForTest(t, rt, cookie, "?kind=pipeline")
	it := recoveryKindForTest(t, res, recoveryKindPipeline).Items[0]
	if res.CanRerun != 0 || res.NeedsPick != 1 || !it.CanRerun || !it.NeedsPick || !slices.Equal(it.PickReasons, []string{recoveryDeploys, recoveryStartsPipelines}) {
		t.Errorf("chained deploy = %+v (totals %d, %d)", it, res.CanRerun, res.NeedsPick)
	}
}

func TestRecoveryPipelinePick(t *testing.T) {
	tests := []struct {
		name string
		eff  pipelineRerunEffects
		want []string
	}{
		{"changes nothing else", pipelineRerunEffects{Known: true}, nil},
		{"could not be read", pipelineRerunEffects{}, []string{recoveryUnknown}},
		{"hidden target", pipelineRerunEffects{Known: true, HiddenTargets: 1}, []string{recoveryDeploys}},
		{"newer deployment", pipelineRerunEffects{Known: true, Targets: []string{"web"}, NewerDeployment: true}, []string{recoveryDeploys, recoveryNewerDeployment}},
		{"starts another", pipelineRerunEffects{Known: true, Starts: []string{"ship"}}, []string{recoveryStartsPipelines}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var it recoveryItem
			recoveryPipelinePick(&it, tc.eff)
			if it.NeedsPick != (len(tc.want) > 0) || !slices.Equal(it.PickReasons, tc.want) || (it.PickText == "") == it.NeedsPick {
				t.Errorf("pick = %v %v %q, want %v", it.NeedsPick, it.PickReasons, it.PickText, tc.want)
			}
		})
	}
}

func seedComposeBackupForRecovery(t *testing.T, db *store.DB, app, id, status string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	recoveryMust(t, db.StartComposeServiceBackupRun(ctx, store.ComposeServiceBackupRun{ID: id, App: app, Service: "db", TargetID: "bkt_test1", StartedAt: at.Format(time.RFC3339)}))
	recoveryMust(t, db.FinishComposeServiceBackupRun(ctx, id, status, 0, "", "bucket unreachable", at.Format(time.RFC3339)))
}

func TestRecovery_ComposeDatabaseBackups(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	wireRecoveryForTest(f.rt, f.db)
	WithComposeDBBackupRunner(&fakeComposeDBRunner{calls: make(chan [4]string, 1)})(f.rt)
	seedBackupTargetForAPI(t, f.db)
	for _, s := range []struct{ app, proj, env string }{{"stacka", projA, envA}, {"stackb", projB, envB}} {
		recoveryMust(t, f.db.SaveApp(ctx, store.App{ID: s.app, Name: s.app, CreatedAt: "2026-11-08T00:00:00Z", UpdatedAt: "2026-11-08T00:00:00Z"}))
		recoveryMust(t, f.db.SaveDesiredService(ctx, store.DesiredService{Name: s.app + "-db", Image: "postgres:16", AppID: s.app}))
		recoveryMust(t, f.db.UpdateServiceProject(ctx, s.app+"-db", s.proj))
		recoveryMust(t, f.db.SetServiceEnvironment(ctx, s.app+"-db", s.env))
		recoveryMust(t, f.db.UpsertComposeServiceBackup(ctx, store.ComposeServiceBackup{App: s.app, Service: "db", Engine: store.EnginePostgres, BackupTargetID: "bkt_test1", Enabled: true}))
		seedComposeBackupForRecovery(t, f.db, s.app, "cbk_"+s.app, store.BackupStatusFailed, at)
	}
	list := func(role, query string) []recoveryItem {
		return recoveryKindForTest(t, getRecoveryForTest(t, f.rt, f.cookies[role], query), recoveryKindBackup).Items
	}
	for role, want := range map[string]string{store.TeamRoleOwner: "", store.TeamRoleViewer: recoveryNoPermission} {
		items := list(role, "?kind=backup")
		if len(items) != 1 || items[0].ID != "cbk_stacka" || items[0].App != "stacka" || items[0].Service != "db" || items[0].Blocked != want || items[0].CanRerun != (want == "") {
			t.Errorf("%s = %+v, want only stacka/db blocked %q", role, items, want)
		}
	}
	if items := list(store.TeamRoleOwner, "?app=stackb"); len(items) != 0 {
		t.Errorf("other team's app = %+v, want empty", items)
	}
	seedComposeBackupForRecovery(t, f.db, "stacka", "cbk_new", store.BackupStatusSucceeded, at.Add(time.Minute))
	if items := list(store.TeamRoleOwner, "?kind=backup"); len(items) != 1 || items[0].Blocked != recoverySucceededSince {
		t.Errorf("after a success = %+v", items)
	}
}

type recoveryDRFake struct {
	ControlPlaneDR
	status cpbackup.Status
}

func (f recoveryDRFake) Status(context.Context) (cpbackup.Status, error) { return f.status, nil }

func TestRecovery_ControlPlaneAndMailBackups(t *testing.T) {
	rt, db, cookie := mailScheduleRouter(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	rt.SetControlPlaneDR(recoveryDRFake{status: cpbackup.Status{Enabled: true, LastAttemptAt: &at, LastBackupError: "bucket unreachable"}}, nil)
	recoveryMust(t, db.SaveMailBackupSchedule(ctx, store.MailBackupSchedule{App: "mail", Enabled: true, Cron: "0 3 * * *", Keep: 3}, at.Add(-time.Hour)))
	s, _, err := db.GetMailBackupSchedule(ctx, "mail")
	recoveryMust(t, err)
	_, err = db.ClaimMailBackupRun(ctx, "mail", s.AnchorAt, at)
	recoveryMust(t, err)
	recoveryMust(t, db.FinishMailBackupRun(ctx, "mail", store.MailBackupRunFailed, "container stopped"))

	res := getRecoveryForTest(t, rt, cookie, "")
	for kind, id := range map[string]string{recoveryKindControlPlane: recoveryCPOffbox, recoveryKindMail: "mail"} {
		k := recoveryKindForTest(t, res, kind)
		if len(k.Items) != 1 || k.Items[0].ID != id || !k.Items[0].CanRerun || !k.Items[0].FailedAt.Equal(at) {
			t.Errorf("%s = %+v, want one rerunnable %s", kind, k, id)
		}
	}

	u := storeUserWithAbilitiesForTest(t, db, "writer@recovery.test", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	other := getRecoveryForTest(t, rt, sessionCookieForTest(t, rt, u.ID), "")
	for _, kind := range []string{recoveryKindControlPlane, recoveryKindMail} {
		if k := recoveryKindForTest(t, other, kind); k.State != recoveryStateNoAccess || len(k.Items) != 0 {
			t.Errorf("%s without root = %+v, want no_access", kind, k)
		}
	}
}
