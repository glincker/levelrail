package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/kit/netguard"
)

func TestNotificationDeliveries_FailedTestNeverLeaksWebhookURL(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	const token = "T0-B0-leakcheck" //nolint:gosec // test fixture, not a credential
	// A closed listener makes the client fail with a transport error that embeds the full URL.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_leak", Name: "ops", Kind: alerting.NotifySlack, NotifyURL: srv.URL + "/hook/" + token + "?k=v", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/chn_leak/test", ""))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Body.String(), "k=v") {
		t.Fatalf("test send: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels/chn_leak/deliveries", ""))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"success":false`) || strings.Contains(body, token) || strings.Contains(body, "k=v") || strings.Contains(body, srv.URL) {
		t.Fatalf("deliveries: %d %s", rec.Code, body)
	}
}
