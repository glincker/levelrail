package api

import (
	"context"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestAttentionDeliveryReportsUnroutedChannels(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithNotificationChannels(adb))
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	for _, c := range []alerting.NotificationChannel{
		{ID: "chn_a", Enabled: true},
		{ID: "chn_off", Enabled: false},
		{ID: "chn_proj", Enabled: true, ProjectID: "prj_1"},
	} {
		c.Name, c.Kind, c.NotifyURL = c.ID, alerting.NotifyGeneric, "https://example.com/hook"
		if err := adb.SaveNotificationChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []string {
		return rt.attentionDeliveryResource(httptest.NewRequest("GET", "/", nil)).UnroutedChannelIDs
	}
	if got := read(); !slices.Equal(got, []string{"chn_a"}) {
		t.Fatalf("no chosen channel: unrouted = %v", got)
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyAttentionNotifyChannels, []byte(`"chn_a"`), "test"); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 0 {
		t.Fatalf("chosen channel: unrouted = %v", got)
	}
}
