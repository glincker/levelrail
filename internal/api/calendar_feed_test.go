package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestCalendarFeedShowsOnlyTheOwnersData(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	adb := newTestAlertingDB(t)
	f.rt.alertNoise = adb
	f.rt.SetScheduledMaintenance(f.db)

	start := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	for _, w := range []store.MaintenanceWindow{
		{ID: "smw_mine", Title: "mine", Message: "line one\r\nBEGIN:VEVENT", Scope: store.MaintenanceScopeApp, Target: appA},
		{ID: "smw_theirs", Title: "theirs-app", Scope: store.MaintenanceScopeApp, Target: appB},
		{ID: "smw_proj", Title: "theirs-project", Scope: store.MaintenanceScopeProject, Target: projB},
		{ID: "smw_all", Title: "everyone", Scope: store.MaintenanceScopeAll},
	} {
		w.StartsAt, w.EndsAt, w.CreatedAt = start, start.Add(time.Hour), time.Now()
		if _, err := f.db.InsertMaintenanceWindow(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []alerting.MaintenanceWindow{
		{ID: "mw_both", Name: "nightly", Scope: alerting.ScopeApp, Targets: []string{appA, appB}},
		{ID: "mw_theirs", Name: "theirs-cron", Scope: alerting.ScopeApp, Targets: []string{appB}},
		{ID: "mw_all", Name: "instance-cron", Scope: alerting.ScopeAll},
	} {
		w.Cron, w.Duration, w.Enabled = "0 3 * * *", time.Hour, true
		if err := adb.SaveMaintenanceWindow(ctx, w); err != nil {
			t.Fatal(err)
		}
	}

	viewer := f.members[store.TeamRoleViewer]
	do := func(method, target string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(w, req)
		return w
	}
	create := func() calendarFeedCreated {
		w := do(http.MethodPost, "/api/v1/calendar-feed", f.cookies[store.TeamRoleViewer])
		if w.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
		var out calendarFeedCreated
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	first := create()
	feed := do(http.MethodGet, first.Path, nil)
	if feed.Code != http.StatusOK || !strings.HasPrefix(feed.Header().Get("Content-Type"), "text/calendar") {
		t.Fatalf("feed: %d %s", feed.Code, feed.Body)
	}
	body := strings.ReplaceAll(feed.Body.String(), "\r\n ", "")
	for _, want := range []string{"Maintenance: mine", "Maintenance: nightly", appA, `line one\nBEGIN:VEVENT`} {
		if !strings.Contains(body, want) {
			t.Errorf("feed lacks %q:\n%s", want, body)
		}
	}
	for _, leak := range []string{"theirs", "everyone", appB, projB, "instance-cron", "\r\nBEGIN:VEVENT\r\nBEGIN"} {
		if strings.Contains(body, leak) {
			t.Errorf("feed leaks %q:\n%s", leak, body)
		}
	}

	second := create()
	if w := do(http.MethodGet, first.Path, nil); w.Code != http.StatusNotFound {
		t.Errorf("rotated link: %d", w.Code)
	}
	if w := do(http.MethodDelete, "/api/v1/calendar-feed", f.cookies[store.TeamRoleViewer]); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if w := do(http.MethodGet, second.Path, nil); w.Code != http.StatusNotFound {
		t.Errorf("revoked link: %d", w.Code)
	}

	third := create()
	if err := f.db.DeleteUser(ctx, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if w := do(http.MethodGet, third.Path, nil); w.Code != http.StatusNotFound {
		t.Errorf("removed user's link: %d", w.Code)
	}
}

func TestCalendarTextCannotInjectLines(t *testing.T) {
	out := renderCalendar("n", []calendarEvent{{UID: "u", Summary: "a\r\nATTENDEE:x;y,z\\\rEND:VCALENDAR\x00", Description: strings.Repeat("é", 120)}}, time.Now())
	for _, line := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(line) > 75 || strings.ContainsAny(line, "\r\n\x00") || strings.HasPrefix(line, "ATTENDEE") {
			t.Errorf("bad line %q", line)
		}
	}
	if strings.Count(out, "\r\nEND:VCALENDAR") != 1 || !strings.Contains(out, `SUMMARY:a\nATTENDEE:x\;y\,z\\\nEND:VCALENDAR`) {
		t.Errorf("escaping: %s", out)
	}
}

func TestCalendarFeedTokenIsNotLogged(t *testing.T) {
	if got := loggablePath(calendarFeedPrefix + "s3cret.ics"); strings.Contains(got, "s3cret") {
		t.Errorf("logged path keeps the token: %s", got)
	}
}

func TestCalendarFeedEndsWithTheOwnersCredentials(t *testing.T) {
	f := newTeamFixture(t)
	viewer := f.members[store.TeamRoleViewer]
	do := func(method, target string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.AddCookie(f.cookies[store.TeamRoleViewer])
		w := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(w, req)
		return w
	}
	active := func() bool {
		_, err := f.db.GetCalendarFeed(context.Background(), viewer.ID)
		return err == nil
	}
	// Ordered: revoking all sessions first would leave sign out everywhere unauthenticated.
	for _, c := range []struct {
		name string
		end  func()
	}{
		{"sign out everywhere", func() { do(http.MethodPost, "/api/v1/auth/sessions/revoke-others", "") }},
		{"password change", func() {
			f.rt.resetSignInTrust(context.Background(), httptest.NewRequest(http.MethodPost, "/", nil), viewer.ID, "password_changed")
		}},
		{"all sessions revoked", func() { _ = f.rt.sessions.revokeAll(viewer.ID) }},
	} {
		name, end := c.name, c.end
		if err := f.db.SaveCalendarFeed(context.Background(), store.CalendarFeed{UserID: viewer.ID, TokenHash: name, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if !active() {
			t.Fatal("feed not saved")
		}
		end()
		if active() {
			t.Errorf("%s kept the feed", name)
		}
	}
}

func TestCalendarFeedRefusesAgentTokens(t *testing.T) {
	f := newTeamFixture(t)
	for _, rec := range []*store.APIToken{{ID: "t1", AgentID: "a1"}, {ID: "t2", AgentName: "bot"}, {ID: "t3", Name: AIAssistantTokenName}} {
		if f.rt.calendarFeedTokenUsable(context.Background(), rec) {
			t.Errorf("agent token %s may own a feed", rec.ID)
		}
	}
}
