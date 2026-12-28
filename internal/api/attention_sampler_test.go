package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionSampleVisibilityAndSilence(t *testing.T) {
	app := attention.Item{ID: "x:web", Kind: "x", Subject: "web", Severity: attention.Critical, Title: "web", Link: "/apps/web/logs", Class: attention.ClassIncident}
	rootOnly := attention.Item{ID: "y:srv", Kind: "y", Subject: "srv", Severity: attention.Critical, Title: "srv", Link: "/nodes", Class: attention.ClassIncident}
	advice := attention.Item{ID: "z:web", Kind: "z", Subject: "web", Severity: attention.Info, Class: attention.ClassRecommendation}
	now := time.Now()
	silences := []store.Silence{{ID: "s1", IssueKey: "y:srv", CreatedBy: "dana", CreatedAt: now}}

	got := attentionSample([]attention.Item{app, rootOnly, advice}, []attention.Item{app}, silences, now)
	if len(got) != 2 {
		t.Fatalf("recommendations are not warnings, got %+v", got)
	}
	if !got[0].ReadVisible || got[0].App != "web" {
		t.Fatalf("app item: %+v", got[0])
	}
	if got[1].ReadVisible || !got[1].Silenced || got[1].SilencedBy != "dana" {
		t.Fatalf("root only item: %+v", got[1])
	}
}

func TestSampleAttentionKeepsEpisodeOpenOnFailedRead(t *testing.T) {
	rt, _ := newTestRouter(t)
	before := rt.attentionReadFailures.Load()
	rt.logger.Warn("api: attention feed: list failed")
	rt.logger.Warn("api: unrelated")
	if got := rt.attentionReadFailures.Load() - before; got != 1 {
		t.Fatalf("failed reads counted = %d, want 1", got)
	}
	if err := rt.sampleAttention(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
}

type flakyAttentionStore struct {
	*store.DB
	failKey      string
	failSilences bool
}

func (s *flakyAttentionStore) SaveAttentionEpisode(ctx context.Context, e store.AttentionEpisode) error {
	if e.Key == s.failKey {
		return errors.New("save failed")
	}
	return s.DB.SaveAttentionEpisode(ctx, e)
}

func (s *flakyAttentionStore) ListSilences(ctx context.Context) ([]store.Silence, error) {
	if s.failSilences {
		return nil, errors.New("list failed")
	}
	return s.DB.ListSilences(ctx)
}

func newAttentionSamplerRouter(t *testing.T) (*Router, *store.DB, *captureEvents) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	events := &captureEvents{}
	rt.eventWebhooks = events
	if err := db.CreateUser(context.Background(), store.User{ID: "usr_root", Email: "dana@example.com", Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	return rt, db, events
}

func sampleNow(t *testing.T, rt *Router) {
	t.Helper()
	if err := rt.sampleAttention(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// loginEvents returns the payloads of one type that are about a failed sign in warning.
func loginEvents(events *captureEvents, typ string) []map[string]any {
	events.mu.Lock()
	defer events.mu.Unlock()
	var out []map[string]any
	for _, e := range events.got {
		if e.Type == typ && e.Data["kind"] == attention.KindLoginAnomaly {
			out = append(out, e.Data)
		}
	}
	return out
}

func TestAttentionEventSilencedThenOpened(t *testing.T) {
	rt, db, events := newAttentionSamplerRouter(t)
	ctx := context.Background()
	rt.sec.failures.addEvent(anomalyKindAccount, "sam", time.Now())
	key := attention.KindLoginAnomaly + ":sam:" + anomalyKindAccount
	if err := db.CreateSilence(ctx, store.Silence{ID: "s1", IssueKey: key, CreatedBy: "dana", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	sampleNow(t, rt)
	if got := loginEvents(events, eventtypes.AttentionOpened); len(got) != 0 {
		t.Fatalf("silenced warning announced: %v", got)
	}
	if err := db.DeleteSilence(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	flaky := &flakyAttentionStore{DB: db, failSilences: true}
	rt.apps = flaky
	sampleNow(t, rt)
	if got := loginEvents(events, eventtypes.AttentionOpened); len(got) != 0 {
		t.Fatalf("announced with silences unknown: %v", got)
	}
	flaky.failSilences = false
	sampleNow(t, rt)
	sampleNow(t, rt)
	got := loginEvents(events, eventtypes.AttentionOpened)
	if len(got) != 1 {
		t.Fatalf("opened events = %v, want 1", got)
	}
	if cmd, _ := got[0]["next_command"].(string); !strings.HasSuffix(cmd, "audit-log --failed") {
		t.Fatalf("next_command = %q", cmd)
	}
}

func TestAttentionEventRedactsSubjectAndKey(t *testing.T) {
	rt, _, events := newAttentionSamplerRouter(t)
	rt.sec.failures.addEvent(anomalyKindAccount, "password=hunter2value", time.Now())
	sampleNow(t, rt)
	got := loginEvents(events, eventtypes.AttentionOpened)
	if len(got) != 1 {
		t.Fatalf("opened events = %v, want 1", got)
	}
	if all := events.json(t); strings.Contains(all, "hunter2value") {
		t.Fatalf("secret left the server: %s", all)
	}
	if key, _ := got[0]["key"].(string); !strings.HasPrefix(key, "redacted:") {
		t.Fatalf("key = %q", key)
	}
}

func TestAttentionEventCapPerRound(t *testing.T) {
	rt, _, events := newAttentionSamplerRouter(t)
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyAttentionHourlyCap, []byte(`2`), "test"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c", "d"} {
		rt.sec.failures.addEvent(anomalyKindAccount, name, time.Now())
	}
	sampleNow(t, rt)
	if n := strings.Count(events.json(t), eventtypes.AttentionOpened); n != 2 {
		t.Fatalf("opened in one round = %d, want 2", n)
	}
	for range 5 {
		sampleNow(t, rt)
	}
	if got := loginEvents(events, eventtypes.AttentionOpened); len(got) != 4 {
		t.Fatalf("opened in total = %d, want 4", len(got))
	}
}

func TestAttentionEventClearedSurvivesLaterSaveFailure(t *testing.T) {
	rt, db, events := newAttentionSamplerRouter(t)
	now := time.Now()
	ep := func(id string, told time.Time) store.AttentionEpisode {
		return store.AttentionEpisode{
			ID: id, Key: "gone:" + id, Kind: attention.KindLoginAnomaly, Severity: attention.Warning,
			OpenedAt: now, ClearedAt: now, EventOpenedAt: told,
		}
	}
	changed := []store.AttentionEpisode{ep("ep_told", now), ep("ep_never", time.Time{}), ep("ep_fail", now)}
	flaky := &flakyAttentionStore{DB: db, failKey: "gone:ep_fail"}
	if err := rt.saveAttentionChanges(context.Background(), flaky, changed); err == nil {
		t.Fatal("want the save error")
	}
	got := loginEvents(events, eventtypes.AttentionCleared)
	if len(got) != 1 || got[0]["episode_id"] != "ep_told" {
		t.Fatalf("cleared events = %v, want only ep_told", got)
	}
}

func TestEventWebhookDocsClaimNoOfflineNodeWarning(t *testing.T) {
	doc, err := os.ReadFile("../../docs/event-webhooks.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(doc), "offline node") {
		t.Fatal("no server warning source reports an offline node")
	}
}

func TestAttentionScope(t *testing.T) {
	for _, tc := range []struct{ kind, subject, link, want string }{
		{"app", "web", "/apps/web/logs?tab=errors", "app:web"},
		{"backup_overdue", "main", "/databases/main", "database:main"},
		{"tls", "a.example.com", "/domains/a.example.com", "domain:a.example.com"},
		{attention.KindMaintenanceLong, "a.example.com", "/domains", "domain:a.example.com"},
		{attention.KindStackDrift, "shop", "/settings/stacks", "stack:shop"},
		{"stack_approval", "shop prod", "/settings/stacks?stack=shop+prod&rev=2", "stack:shop prod"},
		{"db_security_updates", "databases", "/databases", ""},
		{attention.KindBaseImageRebuild, "apps", "/apps/", ""},
		{attention.KindAppAddressBroken, "web", "/apps/web/environment", ""},
		{"node", "srv", "/nodes/srv", ""},
	} {
		if got := attentionScope(tc.kind, tc.subject, tc.link); got != tc.want {
			t.Errorf("attentionScope(%s, %s) = %q, want %q", tc.kind, tc.link, got, tc.want)
		}
	}
}

// Warnings about one tenant's app, database or domain, and about the server, stay from the others
// in every place that lists them.
func TestWarningsStayWithWhoCanReadTheirResource(t *testing.T) {
	rt, tok, cookie := newScopedListFixture(t)
	db := rt.apps.(*store.DB)
	rt.inbox = rt.alertNoise.(InboxStore)
	ctx, now := context.Background(), time.Now()
	for title, link := range map[string]string{
		"alpha-app-warn": "/apps/alpha-app", "beta-app-warn": "/apps/beta-app",
		"alpha-db-warn": "/databases/alpha-db", "beta-db-warn": "/databases/beta-db",
		"alpha-domain-warn": "/domains/alpha.example.com", "beta-domain-warn": "/domains/beta.example.com",
		"stray-domain-warn": "/domains/nobody.example.com", "server-warn": "/nodes/srv",
	} {
		e := store.AttentionEpisode{ID: title, Key: "k:" + title, Kind: "k", Severity: attention.Critical, Title: title, Link: link, ReadVisible: true, OpenedAt: now}
		if err := db.SaveAttentionEpisode(ctx, e); err != nil {
			t.Fatal(err)
		}
		rt.recordAttentionInbox(ctx, e, now, true, "")
	}
	history := rt.inbox.(noticeHistoryWriter)
	// Written before rows had a scope: App may name a database, so nobody but an admin gets it.
	for _, e := range []alerting.HistoryEntry{
		{RuleID: "attention:old", RuleName: "old-row-warn", RuleKind: attentionInboxRuleKind, App: "alpha-app"},
		{RuleID: "branch", RuleName: "beta-branch-row", RuleKind: "branch", ResourceID: "database-branch:beta-db@1"},
		{RuleID: "branch", RuleName: "alpha-branch-row", RuleKind: "branch", ResourceID: "database-branch:alpha-db@1"},
		{RuleID: recoveryNudgeRuleID, RuleName: "someone-elses-nudge", ResourceID: "recovery:u9@1"},
	} {
		e.Severity, e.Event, e.Outcome = alerting.SeverityCritical, alerting.EventFired, alerting.OutcomeSent
		if err := history.RecordHistory(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string, admin bool) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := authedRequest(t, cookie, http.MethodGet, path, "")
		if !admin {
			req = httptest.NewRequest(http.MethodGet, path, nil)
			bearer(tok)(req)
		}
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	mine := []string{"alpha-app-warn", "alpha-db-warn", "alpha-domain-warn"}
	hidden := []string{"beta-app-warn", "beta-db-warn", "beta-domain-warn", "stray-domain-warn", "server-warn"}
	inboxHidden := append([]string{"old-row-warn", "beta-branch-row", "someone-elses-nudge", "rule-platform"}, hidden...)
	for path, hide := range map[string][]string{
		"/api/v1/attention/history": hidden,
		"/api/v1/inbox":             inboxHidden,
		"/api/v1/alert-history":     append([]string{"old-row-warn"}, hidden...),
	} {
		scoped, full := get(path, false), get(path, true)
		for _, want := range mine {
			if !strings.Contains(scoped, want) {
				t.Errorf("%s lost %s: %s", path, want, scoped)
			}
		}
		for _, leak := range hide {
			if strings.Contains(scoped, leak) {
				t.Errorf("%s leaks %s", path, leak)
			}
			if !strings.Contains(full, leak) {
				t.Errorf("%s hides %s from an admin", path, leak)
			}
		}
	}
	// Three warnings, the alpha rule and the alpha branch.
	if got := get("/api/v1/inbox/unread-count", false); !strings.Contains(got, `"unread":5`) {
		t.Errorf("unread = %s, want 5", got)
	}

	canSee, err := rt.InboxVisibilityFor(ctx, store.PrincipalTypeToken+":scoped-tok")
	if err != nil {
		t.Fatal(err)
	}
	if !canSee(alerting.HistoryEntry{App: "alpha-app"}) || canSee(alerting.HistoryEntry{App: "beta-app"}) || canSee(alerting.HistoryEntry{}) {
		t.Error("the digest filter differs from the inbox")
	}
	if _, err := rt.InboxVisibilityFor(ctx, store.PrincipalTypeUser+":gone"); err == nil {
		t.Error("a deleted user still gets a digest")
	}
}

func TestAttentionSamplerIdentityReadsAllSources(t *testing.T) {
	rt, _, _ := newAttentionSamplerRouter(t)
	ctx := context.Background()
	r, err := attentionViewerRequest(ctx, "usr_root", []string{AbilityRoot})
	if err != nil {
		t.Fatal(err)
	}
	if member, err := rt.callerIsInstanceMember(r); err != nil || !member {
		t.Fatalf("instance member = %v, %v", member, err)
	}
	if _, _, _, err := rt.resolveCaller(ctx, r); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	if !rt.callerHasAbility(r, AbilityWriteSensitive) {
		t.Fatal("root sampler lacks an ability")
	}
	before := rt.attentionReadFailures.Load()
	for _, ability := range []string{AbilityRoot, AbilityRead} {
		if _, err := rt.attentionViewItems(ctx, "usr_root", ability, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got := rt.attentionReadFailures.Load() - before; got != 0 {
		t.Fatalf("failed source reads = %d, want 0", got)
	}
}

func TestAttentionSamplerIdentityNotReachableByRequests(t *testing.T) {
	rt, _, _ := newAttentionSamplerRouter(t)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
	if _, ok := attentionViewerFrom(r.Context()); ok {
		t.Fatal("a client request carries the sampler identity")
	}
	if _, err := rt.callerIsInstanceMember(r); err == nil {
		t.Fatal("a request without session or token resolved a caller")
	}
	if _, _, _, err := rt.resolveCaller(r.Context(), r); err == nil {
		t.Fatal("a request without session or token passed the recheck")
	}
	if rt.callerHasAbility(r, AbilityRead) {
		t.Fatal("a request without session or token holds an ability")
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("feed = %d, want 401", rec.Code)
	}
}
