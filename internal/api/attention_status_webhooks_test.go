package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestStatusWebhookAttention_RaiseAndClearOnResume(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.statusHooksStore = db
	ctx := context.Background()
	if err := db.CreateStatusWebhook(ctx, store.StatusWebhook{ID: "wh1", URL: "https://hooks.example/T0/sekrit", Label: "ops"}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.SetStatusWebhookPaused(ctx, "wh1", true, statusWebhookAutoPauseReason); err != nil {
		t.Fatal(err)
	}
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil))
	items := rt.statusWebhookAttentionItems(req, []string{AbilityRoot})
	if len(items) != 1 || items[0].Params["id"] != "wh1" || strings.Contains(items[0].Detail+items[0].Title, "sekrit") {
		t.Fatalf("items = %+v", items)
	}
	if got := rt.statusWebhookAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("non root saw %+v", got)
	}
	if err := db.SetStatusWebhookPaused(ctx, "wh1", false, ""); err != nil {
		t.Fatal(err)
	}
	if got := rt.statusWebhookAttentionItems(req, []string{AbilityRoot}); got != nil {
		t.Fatalf("after resume = %+v", got)
	}
}
