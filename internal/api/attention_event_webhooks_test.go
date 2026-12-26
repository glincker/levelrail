package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/store"
)

func TestEventWebhookAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.SetEventWebhooks(eventhook.NewService(eventhook.Deps{Store: db}))
	ctx := context.Background()
	const now = "2026-01-01T00:00:00Z"
	if err := db.SaveEventWebhook(ctx, store.EventWebhook{ID: "whk_a", Name: "ops", URL: "https://hooks.example/x", Enabled: true, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"dlv_1", "dlv_2"} {
		if err := db.SaveEventDelivery(ctx, store.EventWebhookDelivery{ID: id, WebhookID: "whk_a", EventID: id, EventType: "app.deploy", Payload: "{}",
			State: store.EventDeliveryDead, LastError: `Post "https://hooks.example/T0/sekrit": refused`, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil))
	items := rt.eventWebhookAttentionItems(req, []string{AbilityRoot})
	if len(items) != 1 || items[0].Params["count"] != "2" || strings.Contains(items[0].Detail, "sekrit") {
		t.Fatalf("items = %+v", items)
	}
	if got := rt.eventWebhookAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("non root saw %+v", got)
	}
	if err := db.DeleteEventWebhook(ctx, "whk_a"); err != nil {
		t.Fatal(err)
	}
	if got := rt.eventWebhookAttentionItems(req, []string{AbilityRoot}); got != nil {
		t.Fatalf("after delete %+v", got)
	}
}
