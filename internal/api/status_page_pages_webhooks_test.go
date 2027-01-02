package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/statuswebhook"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusSubPage_WebhooksGetOnlyTheirPageEvents(t *testing.T) {
	t.Setenv(statuswebhook.EnvAllowPrivate, "true")
	t.Setenv(statuswebhook.EnvAllowHTTP, "true")
	rt, db, cookie := newStatusRouter(t, 1000)
	ctx := context.Background()
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"title":"Main"}`); rec.Code != http.StatusOK {
		t.Fatalf("enable default: %d %s", rec.Code, rec.Body)
	}
	a := createSubPage(t, rt, cookie, `{"slug":"a","enabled":true}`)
	if err := db.SaveStatusComponent(ctx, store.StatusComponent{ID: "sc_a", Kind: "app", Target: "web", DisplayName: "Customer A"}); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page/pages/"+a.ID+"/components", `{"component_ids":["sc_a"]}`); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{`{"url":"http://127.0.0.1:1/main"}`, `{"url":"http://127.0.0.1:1/a","page_id":"` + a.ID + `"}`} {
		if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/webhooks", body); rec.Code != http.StatusCreated {
			t.Fatalf("add webhook: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/incidents", `{"title":"A down","kind":"incident","status":"investigating","body":"looking","component_ids":["sc_a"]}`); rec.Code != http.StatusCreated {
		t.Fatalf("incident: %d %s", rec.Code, rec.Body)
	}
	hooks, err := db.ListStatusWebhooks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hooks {
		got, err := db.ListStatusWebhookDeliveries(ctx, h.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if h.PageID == a.ID {
			want = 1
		}
		if len(got) != want {
			t.Errorf("page %q: %d deliveries, want %d", h.PageID, len(got), want)
		}
	}
}
