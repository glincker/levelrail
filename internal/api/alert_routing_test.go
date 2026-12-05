package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAlertRoutingScope(t *testing.T) {
	rt, db, cookie := newStatusRouterWithAlerts(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_a", Name: "a", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "app-a")
	seedApp(t, db, "app-b")
	if err := db.UpdateServiceProject(ctx, "app-a", "proj_a"); err != nil {
		t.Fatal(err)
	}
	id := func(body string) string {
		s := body[strings.Index(body, `"id":"`)+6:]
		return s[:strings.Index(s, `"`)]
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/notification-channels", `{"name":"A","kind":"generic","notify_url":"https://hooks.example.com/a","project_id":"proj_a"}`)
	ch := id(rec.Body.String())
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"name":"x","app":"app-b","channel_id":"` + ch + `"}`, http.StatusBadRequest},
		{`{"name":"x","default":true,"channel_id":"` + ch + `"}`, http.StatusBadRequest},
		{`{"name":"x","app":"nope","channel_id":"` + ch + `"}`, http.StatusNotFound},
		{`{"name":"ok","app":"app-a","channel_id":"` + ch + `"}`, http.StatusCreated},
	} {
		if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/alert-routes", tc.body); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", tc.body, rec.Code, rec.Body.String(), tc.want)
		}
	}
	rec = apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-routes/preview?app=app-a&severity=critical", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reason":"route"`) {
		t.Errorf("preview = %d %s", rec.Code, rec.Body.String())
	}
	rec = apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-routes/preview?app=app-b", "")
	if !strings.Contains(rec.Body.String(), `"inbox_only":true`) {
		t.Errorf("preview other app = %s", rec.Body.String())
	}
}

func TestAlertRoutingPolicyLimitedCaller(t *testing.T) {
	rt, db, cookie := newStatusRouterWithAlerts(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_empty", Name: "empty", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/notification-channels", `{"name":"A","kind":"generic","notify_url":"https://hooks.example.com/a"}`)
	var ch struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}
	body := func(matcher string) string { return `{"name":"x",` + matcher + `,"channel_id":"` + ch.ID + `"}` }
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/alert-routes", body(`"project_id":"proj_empty"`)); rec.Code != http.StatusCreated {
		t.Fatalf("root project route = %d %s", rec.Code, rec.Body)
	}
	denyTokenFor(t, db, AbilityWrite, "project:proj_empty")
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_more", Name: "more", Document: `{"Statement":[{"Effect":"Deny","Action":["write","read"],"Resource":["team:team_x","project:proj_empty"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_more", "pol_more", store.PrincipalTypeToken, "ws"); err != nil {
		t.Fatal(err)
	}
	call := func(method, payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(method, "/api/v1/alert-routes", payload, "tok-ws"))
		return rec
	}
	for _, payload := range []string{body(`"severity":"critical"`), body(`"default":true`), body(`"project_id":"proj_empty"`), body(`"team_id":"team_x"`)} {
		if rec := call(http.MethodPost, payload); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s, want 403", payload, rec.Code, rec.Body)
		}
	}
	// A write only token lists nothing, so grant read to check the project filter.
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "rd", Name: "rd", TokenHash: hashToken("tok-rd"), Abilities: []string{AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_rd", "pol_more", store.PrincipalTypeToken, "rd"); err != nil {
		t.Fatal(err)
	}
	list := httptest.NewRecorder()
	rt.Handler().ServeHTTP(list, bearerRequest(http.MethodGet, "/api/v1/alert-routes", "", "tok-rd"))
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), "proj_empty") {
		t.Errorf("list = %d %s, want the denied project hidden", list.Code, list.Body)
	}
}
