package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/compliance"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/gameday"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/store"
)

func asInstanceCaller(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), teamScopeKey{}, (*teamScope)(nil)))
}

func asTeamCaller(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), teamScopeKey{}, &teamScope{roles: map[string]string{"t1": "admin"}}))
}

// Server and app names of every team need an instance level person, not just the root ability.
func TestIsInstanceAdmin(t *testing.T) {
	rt, _ := newTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	bearer := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil))
	bearer.Header.Set("Authorization", "Bearer unknown")
	root := []string{AbilityRoot}
	for name, tc := range map[string]struct {
		r         *http.Request
		abilities []string
		want      bool
	}{
		"instance root":        {asInstanceCaller(req), root, true},
		"instance reader":      {asInstanceCaller(req), []string{AbilityRead}, false},
		"team scoped root":     {asTeamCaller(req), root, false},
		"outside a gated call": {httptest.NewRequest(http.MethodGet, "/", nil), root, false},
		"unresolvable bearer":  {bearer, root, false},
	} {
		if got := rt.isInstanceAdmin(tc.r, tc.abilities); got != tc.want {
			t.Errorf("%s = %v, want %v", name, got, tc.want)
		}
	}
}

func TestPatchBatchAndRebootItemsHiddenFromTeamRoot(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	batch := patchBatch{Status: patchRunFailed, Servers: []patchBatchServer{{Name: "other-team", Status: patchRunFailed}}}
	if err := rt.savePatchBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "other-team", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	done := time.Now()
	rt.buildPatcher().record(nodePatchRun{ID: "r1", NodeID: "n1", Status: patchRunSucceeded, FinishedAt: &done, RebootRequired: true}, 0)
	req, root := httptest.NewRequest(http.MethodGet, "/", nil), []string{AbilityRoot}

	own := asInstanceCaller(req)
	if len(rt.patchBatchAttentionItems(own, root)) != 1 || len(rt.nodeRebootAttentionItems(own, root)) != 1 {
		t.Fatal("the instance administrator must see both items")
	}
	team := asTeamCaller(req)
	if got := append(rt.patchBatchAttentionItems(team, root), rt.nodeRebootAttentionItems(team, root)...); len(got) != 0 {
		t.Errorf("team scoped root saw %+v", got)
	}
}

// The feed is open to team scoped callers while the pages behind these items are not.
func TestInstanceItemsHiddenFromTeamRoot(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	root := []string{AbilityRoot}
	past := now.Add(-time.Hour).UTC().Format(time.RFC3339)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	rt, db := newTestRouter(t)

	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 3000}))
	must(db.SetQuota(ctx, quota.ScopeTeam, store.DefaultTeamID, quota.Amounts{Apps: 1}))

	rt.SetEventWebhooks(eventhook.NewService(eventhook.Deps{Store: db}))
	must(db.SaveEventWebhook(ctx, store.EventWebhook{ID: "whk_a", Name: "ops", URL: "https://hooks.example/x", Enabled: true, CreatedAt: past, UpdatedAt: past}))
	must(db.SaveEventDelivery(ctx, store.EventWebhookDelivery{ID: "dlv_1", WebhookID: "whk_a", EventID: "e1", EventType: "app.deploy", Payload: "{}",
		State: store.EventDeliveryDead, NextAttemptAt: past, CreatedAt: past, UpdatedAt: past}))

	rt.SetCompliance(compliance.NewService(ctx, db, t.TempDir(), compliance.NewSigner(make([]byte, 32)), rt.ComplianceSecuritySnapshot, rt.ComplianceUserRemover(), discardLogger()))
	must(db.CreateAccessReviewCampaign(ctx, store.AccessReviewCampaign{ID: "c1", Name: "Q1", Status: store.AccessReviewOpen, DueAt: past, CreatedAt: past}, nil))

	rt.upgradeSchedule = &upgradeScheduleConfig{store: db}
	plan := store.UpgradeSchedule{ID: "u1", TargetVersion: "9.9.9", Source: store.UpgradeSourceManual, Mode: store.UpgradeModeAt, RunAt: past, CreatedAt: past}
	must(db.InsertUpgradeSchedule(ctx, plan))
	plan.State = store.UpgradeScheduleBlocked
	if ok, err := db.UpdateUpgradeSchedule(ctx, plan, store.UpgradeSchedulePending); err != nil || !ok {
		t.Fatalf("block schedule: %v %v", ok, err)
	}

	rt.SetDockerGuard(&fakeDockerGuard{status: dockerguard.Status{Effective: dockerguard.ModeAudit, Running: true}})
	saveGuardDecision(t, db, dockerguard.RuleBindUndeclared, false, now.Add(-time.Minute))

	fixRT, fixDB := newFixitRouter(t)
	must(fixDB.SetFixitStandingEnabled(ctx, "test.fix", true, "root", now))
	must(fixDB.SaveFixitStandingRun(ctx, store.FixitStanding{FixID: "test.fix", Status: store.FixitStandingStopped, Message: "still bad"}))

	dayRT, dayDB := newGameDayRouter(t, true)
	saveRehearsal(t, dayDB, gameday.Report{ID: "gd", State: gameday.StateFailed, Failures: 1, StartedAt: now, FinishedAt: now})

	rotRT, rotDB, _, _ := newRotationRouter(t)
	policy := store.SecretRotationPolicy{ServiceName: "web", EnvKey: "JWT_SECRET", IntervalDays: 30, State: store.SecretRotationFailed, LastError: "x"}
	must(rotDB.UpsertSecretRotationPolicy(ctx, policy, now))
	must(rotDB.SaveSecretRotationProgress(ctx, policy, now))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for name, source := range map[string]func(*http.Request) []attention.Item{
		"quota":           func(r *http.Request) []attention.Item { return rt.quotaAttentionItems(r, root) },
		"event webhooks":  func(r *http.Request) []attention.Item { return rt.eventWebhookAttentionItems(r, root) },
		"access reviews":  func(r *http.Request) []attention.Item { return rt.accessReviewAttentionItems(r, root) },
		"upgrade":         func(r *http.Request) []attention.Item { return rt.upgradeScheduleAttentionItems(r, root) },
		"docker guard":    func(r *http.Request) []attention.Item { return rt.dockerGuardAttentionItems(r, root, now) },
		"standing fixes":  func(r *http.Request) []attention.Item { return fixRT.fixitStandingAttentionItems(r, root) },
		"rehearsal":       func(r *http.Request) []attention.Item { return dayRT.rehearsalAttentionItems(r, root, now) },
		"secret rotation": func(r *http.Request) []attention.Item { return rotRT.secretRotationAttentionItems(r, root) },
	} {
		if got := source(asInstanceCaller(req)); len(got) == 0 {
			t.Errorf("%s: the instance administrator saw nothing", name)
		}
		if got := source(asTeamCaller(req)); len(got) != 0 {
			t.Errorf("%s: team scoped root saw %+v", name, got)
		}
	}
}

// A team scoped root token holder still sees items about their own account, and nobody else's.
func TestAccountItemsAreOwnOnlyForTeamRoot(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	me, err := db.GetUserByEmail(ctx, testAdminUsername)
	must(err)
	other := storeUserForTest(t, db, "other@example.com")
	mintExpiringToken(t, rt, cookie, "mine", 2)
	mintExpiringToken(t, rt, cookie, "theirs", 2)
	_, err = db.ExecContext(ctx, `UPDATE theauth_api_tokens SET owner_id = '01JZZZZZZZZZZZZZZZZZZZZZZZ' WHERE name = 'theirs'`)
	must(err)
	for _, u := range []*store.User{me, &other} {
		must(db.FlagUserForReset(ctx, u.ID, "x", now))
		must(db.SaveTokenHygieneNotice(ctx, store.TokenHygieneNotice{TokenID: "t-" + u.ID, OwnerID: u.ID, TokenName: u.Email, NoticedAt: now}))
		must(db.SaveInvite(ctx, store.Invite{ID: "i-" + u.ID, Email: "x" + u.Email, TokenHash: u.ID, CreatedBy: u.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
		for range rt.sec.failures.acctLimit {
			rt.sec.failures.record(u.Email, "", now)
		}
	}
	must(db.CreateStandaloneDomain(ctx, store.StandaloneDomain{Domain: "unowned.example.com", Target: "192.0.2.10:80", TargetKind: "address"}))
	must(db.SaveDomainMaintenance(ctx, store.DomainMaintenance{Domain: "unowned.example.com", StartedAt: now.Add(-1000 * time.Hour)}))
	rt.tokenState.setGraceFailing(true)

	root := []string{AbilityRoot}
	count := func(items []attention.Item, param string) string {
		if len(items) == 0 {
			return "0"
		}
		if param == "" {
			return strconv.Itoa(len(items))
		}
		return items[0].Params[param]
	}
	req := authedRequest(t, cookie, http.MethodGet, "/", "")
	anonymous := httptest.NewRequest(http.MethodGet, "/", nil)
	for name, tc := range map[string]struct {
		source    func(*http.Request) string
		all, mine string
	}{
		"tokens":      {func(r *http.Request) string { return count(rt.tokenAttentionItems(r, root, now), "count") }, "2", "1"},
		"grace sweep": {func(r *http.Request) string { return count(rt.tokenGraceSweepAttentionItems(r, root), "") }, "1", "0"},
		"hygiene":     {func(r *http.Request) string { return count(rt.tokenHygieneItems(r, root, now), "") }, "2", "1"},
		"anomalies":   {func(r *http.Request) string { return count(rt.loginAnomalyItems(r, root, now), "") }, "2", "1"},
		"flagged":     {func(r *http.Request) string { return count(rt.flaggedAccountItems(r, root), "") }, "2", "1"},
		"invites":     {func(r *http.Request) string { return count(rt.inviteAttentionItems(r, root, now), "pending") }, "2", "1"},
		"maintenance": {func(r *http.Request) string { return count(rt.maintenanceAttentionItems(r, root, now), "") }, "1", "0"},
	} {
		if got := tc.source(asInstanceCaller(req)); got != tc.all {
			t.Errorf("%s: instance administrator = %s, want %s", name, got, tc.all)
		}
		if got := tc.source(asTeamCaller(req)); got != tc.mine {
			t.Errorf("%s: team scoped root = %s, want %s", name, got, tc.mine)
		}
		if got := tc.source(asTeamCaller(anonymous)); got != "0" {
			t.Errorf("%s: team root with no user = %s, want none", name, got)
		}
	}
}

func TestHostAndRestartItemsHiddenFromTeamRoot(t *testing.T) {
	rt, _, _ := newDeadHostRouter(t)
	if _, _, _, err := rt.gitCheckout(context.Background(), deadHostRepo, "main", ""); err == nil {
		t.Fatal("the dead host must fail")
	}
	rt.dataDir = t.TempDir()
	now := time.Now()
	f := protectionFixture{dataDir: rt.dataDir}
	f.addIncident(t, now.Add(-time.Hour), true)
	root := []string{AbilityRoot}
	for name, source := range map[string]func(*http.Request) []attention.Item{
		"git host":        func(r *http.Request) []attention.Item { return rt.gitHostAttentionItems(r, root) },
		"unclean restart": func(r *http.Request) []attention.Item { return rt.uncleanRestartAttentionItems(r, root, now) },
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if got := source(asInstanceCaller(req)); len(got) == 0 {
			t.Errorf("%s: the instance administrator saw nothing", name)
		}
		if got := source(asTeamCaller(req)); len(got) != 0 {
			t.Errorf("%s: team scoped root saw %+v", name, got)
		}
	}
}
