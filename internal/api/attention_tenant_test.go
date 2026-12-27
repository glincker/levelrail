package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

// A team-only caller must not read instance wide channel names through the feed.
func TestAttentionFeedHidesChannelsFromTenants(t *testing.T) {
	f := newTeamFixture(t)
	adb := newTestAlertingDB(t)
	WithNotificationChannels(adb)(f.rt)
	WithNotificationDeliveries(adb)(f.rt)
	ch := alerting.NotificationChannel{ID: "chn_dead", Name: "instance-pager", Kind: alerting.NotifyGeneric, NotifyURL: "https://example.com/hook", Enabled: true}
	if err := adb.SaveNotificationChannel(t.Context(), ch); err != nil {
		t.Fatal(err)
	}
	if err := adb.RecordNotificationDelivery(t.Context(), alerting.NotificationDelivery{ID: "ndl_dead", ChannelID: ch.ID, Trigger: "alert"}); err != nil {
		t.Fatal(err)
	}
	for _, role := range allTeamRoles {
		req := authedRequest(t, f.cookies[role], "GET", "/api/v1/attention/feed", "")
		if got := f.rt.notificationChannelAttentionItems(req, []string{AbilityRead}); len(got) != 0 {
			t.Errorf("%s sees %+v", role, got)
		}
	}
}
