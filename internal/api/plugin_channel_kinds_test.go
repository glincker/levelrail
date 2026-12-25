package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/secrets"
)

func TestPluginChannelKinds(t *testing.T) {
	got := toPluginChannelKinds([]plugin.Record{
		{Name: "chat", Kind: plugin.KindNotificationChannel, State: plugin.StateEnabled, ApprovedAt: "2026-01-01"},
		{Name: "unapproved", Kind: plugin.KindNotificationChannel, State: plugin.StateEnabled},
		{Name: "dns", Kind: plugin.KindDNSProvider, State: plugin.StateEnabled},
	}, func(string) bool { return true })
	if len(got) != 2 || !got[0].Running || got[1].Running {
		t.Fatalf("kinds = %+v", got)
	}
}

func TestStoredCredentialNeverCrossesToAPlugin(t *testing.T) {
	existing := alerting.NotificationChannel{Kind: alerting.NotifySlack, NotifyURL: "sealed"}
	if !handsCredentialToPlugin(existing, createNotificationChannelRequest{Kind: "plugin:chat", NotifyURL: "sealed"}) {
		t.Fatal("kept credential must be refused")
	}
	if handsCredentialToPlugin(existing, createNotificationChannelRequest{Kind: "plugin:chat", NotifyURL: "new"}) {
		t.Fatal("a new credential is fine")
	}
}

func TestPluginChannelKindChangeAsksForTheCredential(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	adb.SetChannelSecrets(secrets.NewManager(db, mk))
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://hooks.slack.com/services/T0/B0/x")
	for _, masked := range []string{"(hidden)", "https://hooks.slack.com/(hidden)", "https://other.example/(hidden)"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/notification-channels/chn_1", `{"name":"x","kind":"plugin:chat","notify_url":"`+masked+`"}`))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Enter the credential again") {
			t.Fatalf("%s: %d %s", masked, rec.Code, rec.Body.String())
		}
	}
	// A masked value on a new channel has nothing to keep.
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", `{"name":"x","kind":"pagerduty","notify_url":"(hidden)"}`))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Enter the credential again") {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPluginChannelKindsFollowThePluginFlag(t *testing.T) {
	if f, gated := featureForPath("/api/v1/plugin-channel-kinds"); !gated || f != experimental.Plugins {
		t.Fatalf("feature = %q, gated = %t", f, gated)
	}
}
