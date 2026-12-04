package api

import (
	"context"
	"net/http"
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
