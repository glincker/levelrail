package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

type removalAnswer struct {
	Cleanup        []removalResult `json:"cleanup"`
	WillNotRestore []string        `json:"will_not_restore"`
}

func removalDelete(t *testing.T, rt *Router, cookie *http.Cookie, target string) removalAnswer {
	t.Helper()
	rec := apiDo(t, rt, cookie, http.MethodDelete, target, "")
	var out removalAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("DELETE %s = %d %s (%v), want 200", target, rec.Code, rec.Body.String(), err)
	}
	return out
}

func TestAppDeleteCleanup_Webhook(t *testing.T) {
	const base = "https://deploy.example.com"
	tests := []struct {
		name       string
		target     string
		byHand     bool
		hostErr    error
		wantState  string
		wantReason string
		wantHooks  int
	}{
		{name: "added by us is removed", target: "/api/v1/apps/web?cleanup=webhook", wantState: removalStateRemoved},
		{name: "added by hand stays", target: "/api/v1/apps/web?cleanup=webhook", byHand: true, wantState: removalStateKept, wantReason: removalReasonByHand, wantHooks: 1},
		{name: "silent git host never fails the delete", target: "/api/v1/apps/web?cleanup=webhook", hostErr: context.DeadlineExceeded, wantState: removalStateUnclear, wantReason: removalReasonUnconfirmed, wantHooks: 1},
		{name: "disconnect removes it too", target: "/api/v1/apps/web/git-source?remove_webhook=true", wantState: removalStateRemoved},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, fake, _ := movingSetup(t)
			ctx := t.Context()
			rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
			<-rt.autoRegisterWebhooks(ctx)
			wantOneHookAt(t, fake, base)
			if tc.byHand {
				if err := rt.setWebhookOwner(ctx, "web", webhookOwnerOther+base); err != nil {
					t.Fatal(err)
				}
			}
			fake.listErr = tc.hostErr
			got := removalDelete(t, rt, loginTestSession(t, rt, rt.gitRel.(*store.DB)), tc.target)
			if len(got.Cleanup) != 1 {
				t.Fatalf("cleanup = %+v, want one item", got.Cleanup)
			}
			item := got.Cleanup[0]
			if item.State != tc.wantState || item.Reason != tc.wantReason || item.Name != base+gitSourceWebhookPath("web") {
				t.Errorf("item = %+v, want %s %q with the full address", item, tc.wantState, tc.wantReason)
			}
			if len(fake.hooks) != tc.wantHooks {
				t.Errorf("hooks left = %d, want %d", len(fake.hooks), tc.wantHooks)
			}
		})
	}
}

// TestAppDeleteCleanup_OutsideRows removes only what names this app, keeps shared hosts and leaves the rest alone.
func TestAppDeleteCleanup_OutsideRows(t *testing.T) {
	rt, db, adb := newTestRouterWithAlerting(t)
	WithStatusPage(db, statuspage.Config{}, 100)(rt)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80, Domains: []string{"web.example.com", "both.example.com/app", "site.example.com/app"}}))
	must(db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", Domains: []string{"site.example.com/docs"}, RootDir: t.TempDir()}))
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web2", Image: "img:1", Port: 80, Domains: []string{"web2.example.com", "both.example.com/api"}}))
	for id, app := range map[string]string{"r-web": "web", "r-web2": "web2"} {
		must(adb.SaveRule(ctx, alerting.Rule{ID: id, Name: "cpu", Kind: alerting.KindThreshold, ResourceID: resourceIDForApp(app), Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 80, Enabled: true}))
	}
	for id, host := range map[string]string{"m-web": "web.example.com", "m-web2": "web2.example.com", "m-both": "both.example.com", "m-site": "site.example.com"} {
		must(db.SaveMonitor(ctx, monitor.Monitor{ID: id, Name: id, Kind: monitor.KindHTTP, Interval: time.Minute, Timeout: time.Second, Spec: monitor.Spec{URL: "https://" + host}}))
	}
	for id, app := range map[string]string{"c-web": "web", "c-web2": "web2"} {
		must(db.SaveStatusComponent(ctx, store.StatusComponent{ID: id, Kind: statuspage.KindApp, Target: app, DisplayName: app}))
	}

	if rec := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web?cleanup=alerts,everything", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown cleanup = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("a refused delete removed the app: %v", err)
	}

	got := removalDelete(t, rt, cookie, "/api/v1/apps/web?cleanup=all")
	states := map[string]string{}
	for _, r := range got.Cleanup {
		states[r.ID] = r.State + r.Reason
	}
	want := map[string]string{"r-web": removalStateRemoved, "c-web": removalStateRemoved, "m-web": removalStateRemoved, "m-both": removalStateKept + removalReasonShared, "m-site": removalStateKept + removalReasonShared}
	if len(states) != len(want) {
		t.Errorf("items = %v, want %v", states, want)
	}
	for id, state := range want {
		if states[id] != state {
			t.Errorf("%s = %q, want %q", id, states[id], state)
		}
	}

	if len(got.WillNotRestore) < 3 {
		t.Errorf("will_not_restore = %v, want the removed rules, status entry and monitor named", got.WillNotRestore)
	}

	rules, err := adb.ListRulesForResource(ctx, resourceIDForApp("web"))
	if err != nil || len(rules) != 0 {
		t.Errorf("rules of a later app with this name = %+v (%v), want none", rules, err)
	}
	components, err := db.ListStatusComponents(ctx)
	if err != nil || len(components) != 1 || components[0].ID != "c-web2" {
		t.Errorf("status components = %+v (%v), want only c-web2", components, err)
	}
	monitors, err := db.ListMonitors(ctx)
	if err != nil || len(monitors) != 3 {
		t.Errorf("monitors = %+v (%v), want the two shared and the other app's", monitors, err)
	}
}

// TestAppDeleteCleanup_ParkedDelete: nothing is removed until a second person approves, then the choice is kept.
func TestAppDeleteCleanup_ParkedDelete(t *testing.T) {
	rt, db, _, requester := newSecretsRestoreRouter(t)
	WithStatusPage(db, statuspage.Config{}, 100)(rt)
	seedProtectedDeployFixture(t, db)
	enableRiskyProjects(t, rt, `["proj_1"]`)
	ctx := context.Background()
	if err := db.SaveStatusComponent(ctx, store.StatusComponent{ID: "c-web", Kind: statuspage.KindApp, Target: "web", DisplayName: "web"}); err != nil {
		t.Fatal(err)
	}

	left := func() int {
		t.Helper()
		list, err := db.ListStatusComponents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if rec := apiDo(t, rt, requester, http.MethodDelete, "/api/v1/apps/web?cleanup=status&remove_dns=true", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("delete = %d %s, want 202", rec.Code, rec.Body.String())
	}
	held := pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)
	if len(held) != 1 || left() != 1 {
		t.Fatalf("approvals = %+v, status entries = %d, want one waiting and nothing removed", held, left())
	}

	if got := approvalAlsoRemoves(held[0]); !slices.Equal(got, []string{removalStatus, removalDNS}) {
		t.Errorf("also removes = %v, want the status entry and DNS", got)
	}

	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web")
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+held[0].ID+"/approve", "")
	var decision deployApprovalDecisionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &decision); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if len(decision.Cleanup) != 1 || decision.Cleanup[0].State != removalStateRemoved {
		t.Errorf("cleanup shown to the approver = %+v, want the removed status entry", decision.Cleanup)
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Error("the approved delete kept the app")
	}
	if left() != 0 {
		t.Error("the approved delete dropped the chosen cleanup")
	}
}

// TestAppDeleteCleanup_RepeatInUndoWindow: no confirm body is needed, and a later restore names what went.
func TestAppDeleteCleanup_RepeatInUndoWindow(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	ctx := context.Background()
	seedApp(t, db, "web")
	if err := db.SaveStatusComponent(ctx, store.StatusComponent{ID: "c-web", Kind: statuspage.KindApp, Target: "web", DisplayName: "web"}); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	before, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web")
	if err != nil {
		t.Fatal(err)
	}
	got := removalDelete(t, rt, cookie, "/api/v1/apps/web?cleanup=status")
	if len(got.Cleanup) != 1 || got.Cleanup[0].State != removalStateRemoved {
		t.Fatalf("repeat = %+v, want the status entry removed", got.Cleanup)
	}
	after, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web")
	if err != nil || !after.DeletedAt.Equal(before.DeletedAt) {
		t.Fatalf("undo entry = %+v (%v), want the same deadline", after, err)
	}
	if needs := undoCategoriesFromSnapshot(after.Snapshot); !slices.Contains(needs, undoStatusEntry) {
		t.Errorf("restore needs = %v, want %s", needs, undoStatusEntry)
	}
}

func TestAppDeleteCleanup_RepeatRefusesAnotherTeam(t *testing.T) {
	f := newTeamFixture(t)
	WithStatusPage(f.db, statuspage.Config{}, 100)(f.rt)
	if err := f.db.SaveStatusComponent(context.Background(), store.StatusComponent{ID: "c-b", Kind: statuspage.KindApp, Target: appB, DisplayName: appB}); err != nil {
		t.Fatal(err)
	}
	root := loginTestSession(t, f.rt, f.db)
	if rec := apiDo(t, f.rt, root, http.MethodDelete, "/api/v1/apps/"+appB, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := f.db.GetRecentlyDeleted(context.Background(), store.RecentlyDeletedApp, appB); err != nil {
		t.Fatalf("no undo entry, the refusal below would prove nothing: %v", err)
	}
	target := "/api/v1/apps/" + appB + "?cleanup=status"
	if rec := apiDo(t, f.rt, f.cookies[store.TeamRoleOwner], http.MethodDelete, target, ""); rec.Code != http.StatusNotFound {
		t.Errorf("another team's deleted app = %d %s, want 404", rec.Code, rec.Body.String())
	}
	// The entry is still there for the instance admin, so the 404 above was the refusal.
	if got := removalDelete(t, f.rt, root, target); len(got.Cleanup) != 1 || got.Cleanup[0].State != removalStateRemoved {
		t.Errorf("repeat by the instance admin = %+v, want the status entry removed", got.Cleanup)
	}
}

// TestAppDelete_DNSOutcome: a provider that cannot be reached must not read as success.
func TestAppDelete_DNSOutcome(t *testing.T) {
	tests := []struct {
		name      string
		reachable bool
		soft      bool
		want      string
	}{
		{"removed at once", true, false, removalStateRemoved},
		{"provider gone", false, false, removalStateUnclear},
		{"waits for the undo window", true, true, removalStateScheduled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newGoLiveFixture(t, "203.0.113.5")
			f.setPolicy(t, `{"auto_dns":true}`)
			seedAppWithDomains(t, f.db)
			f.patchDomains(t, `{"add":["app.example.com"]}`)
			if !tc.reachable {
				f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) { return nil, context.DeadlineExceeded }
			}
			var got []removalResult
			if tc.soft {
				got = removalDelete(t, f.rt, f.cookie, "/api/v1/apps/web?remove_dns=true").Cleanup
			} else {
				ctx := context.WithValue(context.WithValue(context.Background(), removeDNSKey{}, true), dnsReportKey{}, &got)
				if _, err := f.rt.deleteApp(ctx, "web"); err != nil {
					t.Fatal(err)
				}
			}
			if len(got) != 1 || got[0].State != tc.want || got[0].Kind != removalDNS || got[0].Name != "app.example.com" {
				t.Errorf("results = %+v, want one %s", got, tc.want)
			}
		})
	}
}

type reconnectingHookFake struct {
	*movingHookFake
	onDelete func()
}

func (f *reconnectingHookFake) DeleteRepoWebhook(ctx context.Context, i, tok, o, r string, id int64) error {
	f.onDelete()
	return f.movingHookFake.DeleteRepoWebhook(ctx, i, tok, o, r, id)
}

// TestAppDeleteCleanup_ReconnectKeepsHook: an app of the same name connected while the old hook goes gets its own.
func TestAppDeleteCleanup_ReconnectKeepsHook(t *testing.T) {
	rt, moving, _ := movingSetup(t)
	db := rt.gitRel.(*store.DB)
	ctx := t.Context()
	rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, moving, "https://deploy.example.com")
	cookie := loginTestSession(t, rt, db)

	fake := &reconnectingHookFake{movingHookFake: moving, onDelete: func() {
		if err := rt.gitSourceSecrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "whsecret2"); err != nil {
			t.Error(err)
		}
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
			t.Error(err)
		}
		if _, ok := rt.claimWebhookRegistration("web"); ok {
			t.Error("the cleanup does not hold the claim")
		}
		rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	}}
	rt.githubAppClient = fake
	removalDelete(t, rt, cookie, "/api/v1/apps/web/git-source?remove_webhook=true")

	deadline := time.Now().Add(5 * time.Second)
	for {
		rel, err := db.GetGitSourceReliability(ctx, "web")
		if err == nil && rel.WebhookState == store.GitWebhookRegistered && !rt.webhookRegistrationRunning("web") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the new source has no webhook: %+v (%v)", rel, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	wantOneHookAt(t, moving, "https://deploy.example.com")
}
