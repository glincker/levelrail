package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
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
