package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionFeed_DeployItemsRespectAppVisibility(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: app, Image: "nginx:2",
			Status: store.DeployAttemptStatusRefused, Error: "no space", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/attention/feed", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("feed = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, appA) {
		t.Fatalf("team A's own refused deploy missing: %s", body)
	}
	if strings.Contains(body, appB) {
		t.Fatalf("team B's app leaked into team A's feed: %s", body)
	}
}

func TestPathRuleAttentionNamesTheRefusedRuleToThoseWhoSeeTheApp(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "app.example.com")
	const why = "path /api goes to app api, which is not in this domain's project, so it answers 502"
	if err := db.ReplaceDomainConditions(t.Context(), []store.DomainCondition{
		{Domain: "app.example.com", Code: store.DomainCondPathRuleRefused, Severity: store.DomainConditionDegraded, Message: why},
		{Domain: "app.example.com", Code: store.DomainCondTuningDropped, Severity: store.DomainConditionDegraded, Message: "other"},
		{Domain: "gone.example.com", Code: store.DomainCondPathRuleRefused, Severity: store.DomainConditionDegraded, Message: why},
	}); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	items := rt.pathRuleAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "app.example.com" || items[0].Detail != why || items[0].Params["app"] != "web" {
		t.Fatalf("items = %+v, want one for app.example.com", items)
	}
	if got := rt.pathRuleAttentionItems(r, nil); len(got) != 0 {
		t.Fatalf("no read ability = %+v", got)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	rec := serve(rt, authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", ""))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "path_rule_refused") {
		t.Fatalf("denied caller feed = %d %s", rec.Code, rec.Body.String())
	}
}
