package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestPagesNotifyRefusesOtherProjectChannel(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	adb := newTestAlertingDB(t)
	f.rt.notificationChannels, f.rt.deployNotifyTargets = adb, adb
	admin := loginTestSession(t, f.rt, f.db)
	if err := f.db.SaveStaticSite(ctx, store.StaticSite{Name: appA, RootDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := adb.SaveNotificationChannel(ctx, alerting.NotificationChannel{ID: "chn_b", Name: "b", ProjectID: projB,
		Kind: alerting.NotifySlack, NotifyURL: "https://example.com", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	code, body := teamDo(t, f.rt, http.MethodPut, "/api/v1/static-sites/"+appA+"/notify", `{"channel_id":"chn_b"}`, withCookie(admin))
	if code != http.StatusBadRequest {
		t.Fatalf("attach other project's channel = %d %s, want 400", code, body)
	}
	targets, err := adb.ListDeployTargetsForResource(ctx, resourceIDForApp(appA))
	if err != nil || len(targets) != 0 {
		t.Fatalf("targets = %v, %v; want none", targets, err)
	}
}
