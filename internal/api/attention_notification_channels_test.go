package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestNotificationChannelAttention(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithNotificationChannels(adb), WithNotificationDeliveries(adb))
	ctx := context.Background()
	for _, c := range []struct {
		id            string
		enabled, sent bool
	}{
		{"chn_dead", true, false},
		{"chn_ok", true, true},
		{"chn_off", false, false},
	} {
		ch := alerting.NotificationChannel{ID: c.id, Name: c.id, Kind: alerting.NotifyGeneric, NotifyURL: "https://example.com/hook-secret", Enabled: c.enabled}
		if err := adb.SaveNotificationChannel(ctx, ch); err != nil {
			t.Fatal(err)
		}
		if err := adb.RecordNotificationDelivery(ctx, alerting.NotificationDelivery{ID: "ndl_" + c.id, ChannelID: c.id, Trigger: "alert", Success: c.sent}); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	items := rt.notificationChannelAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Params["name"] != "chn_dead" {
		t.Fatalf("items = %+v, want only the failing enabled channel", items)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "hook-secret") {
		t.Fatalf("item carries the channel URL: %s", raw)
	}
	if got := rt.notificationChannelAttentionItems(req, nil); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}
}
