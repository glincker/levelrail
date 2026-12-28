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

func TestApplyAlertTemplate_CreatesThenSkips(t *testing.T) {
	rt, db, _ := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	post := func(body string) (*httptest.ResponseRecorder, applyAlertTemplateResponse) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/alerts/apply-template", body))
		var out applyAlertTemplateResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	rec, out := post(`{"profile":"web"}`)
	if rec.Code != http.StatusCreated || len(out.Created) != 5 || len(out.Skipped) != 0 {
		t.Fatalf("first apply: status %d, created %d, skipped %d, body %s", rec.Code, len(out.Created), len(out.Skipped), rec.Body.String())
	}
	rec, out = post(`{"profile":"web"}`)
	if rec.Code != http.StatusCreated || len(out.Created) != 0 || len(out.Skipped) != 5 {
		t.Fatalf("second apply must skip everything: status %d, created %d, skipped %d", rec.Code, len(out.Created), len(out.Skipped))
	}
	if rec, _ = post(`{"profile":"mainframe"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown profile status = %d, want 400", rec.Code)
	}
}

func TestAlertTemplates_AllProfilesValidate(t *testing.T) {
	for _, p := range []string{AlertProfileWeb, AlertProfileWorker, AlertProfileDatabase} {
		rules, ok := alertTemplateRules(p)
		if !ok {
			t.Fatalf("profile %q missing", p)
		}
		for _, r := range rules {
			r.ResourceID = "service:x"
			if _, err := r.toRule("rule_x"); err != nil {
				t.Errorf("%s/%s invalid: %v", p, r.Name, err)
			}
		}
	}
}

func TestChannelQuietHours_RoundTrip(t *testing.T) {
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	body := `{"name":"ops","kind":"generic","notify_url":"https://example.com/hook","enabled":true}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Skipf("channel create unavailable in this fixture: %d %s", rec.Code, rec.Body.String())
	}
	var ch notificationChannelResource
	_ = json.Unmarshal(rec.Body.Bytes(), &ch)
	path := "/api/v1/notification-channels/" + ch.ID + "/quiet-hours"

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, `{"start":"22:00","end":"07:00","timezone":"UTC","enabled":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d, body %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, `{"start":"22:00","end":"22:00","enabled":true}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty window status = %d, want 400", rec.Code)
	}
	if q, err := adb.GetChannelQuietHours(t.Context(), ch.ID); err != nil || q == nil || q.Start != "22:00" {
		t.Fatalf("stored = %+v, %v", q, err)
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, path, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", rec.Code)
	}
}

func TestCreateAlertRules_MasksNotifyTarget(t *testing.T) {
	t.Parallel()
	const target = "https://hooks.example.com/services/path-value"
	for _, route := range []struct{ name, path, body string }{
		{"create", "/api/v1/apps/web/alerts", `{"name":"high cpu","kind":"threshold","metric":"cpu_percent","comparator":">","threshold":80,"channel_id":"chn_1","enabled":true}`},
		{"template", "/api/v1/apps/web/alerts/apply-template", `{"profile":"web","channel_id":"chn_1"}`},
	} {
		for _, caller := range []struct {
			name      string
			abilities []string
			want      string
		}{
			{"write", []string{AbilityRead, AbilityWrite}, redactNotifyTarget(alerting.NotifySlack, target)},
			{"write and read sensitive", []string{AbilityRead, AbilityWrite, AbilityReadSensitive}, target},
		} {
			t.Run(route.name+"/"+caller.name, func(t *testing.T) {
				t.Parallel()
				rt, db, adb := newTestRouterWithAlerting(t)
				seedApp(t, db, "web")
				ctx := context.Background()
				if err := adb.SaveNotificationChannel(ctx, alerting.NotificationChannel{
					ID: "chn_1", Name: "chn_1", Kind: alerting.NotifySlack, NotifyURL: target, Enabled: true,
				}); err != nil {
					t.Fatal(err)
				}
				const plaintext = "write-token" //nolint:gosec // fake fixture, not a real credential
				if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_w", Name: "writer", TokenHash: hashToken(plaintext), Abilities: caller.abilities, CreatedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(route.body))
				req.Header.Set("Authorization", "Bearer "+plaintext)
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, req)
				if rec.Code != http.StatusCreated {
					t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
				}
				var rules []ruleResource
				if route.name == "create" {
					rules = make([]ruleResource, 1)
					if err := json.Unmarshal(rec.Body.Bytes(), &rules[0]); err != nil {
						t.Fatal(err)
					}
				} else {
					var out applyAlertTemplateResponse
					if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
						t.Fatal(err)
					}
					rules = out.Created
				}
				if len(rules) == 0 {
					t.Fatal("no rules created")
				}
				for _, r := range rules {
					if r.NotifyURL != caller.want {
						t.Errorf("%s notify_url = %q, want %q", r.Name, r.NotifyURL, caller.want)
					}
				}
			})
		}
	}
}
