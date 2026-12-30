package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// newTestRouterWithNotificationChannels wires a real (not faked) tester:
// the test-send endpoint's whole point is proving a connection works.
func newTestRouterWithNotificationChannels(t *testing.T) (*Router, *store.DB, *alerting.DB) {
	t.Helper()
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	tester := alerting.NewDeployDispatcher(adb, nil, nil, nil, nil)
	rt := NewRouter(nil, testBrand(), db,
		WithNotificationChannels(adb), WithNotificationChannelTester(tester), WithNotificationDeliveries(adb))
	return rt, db, adb
}

func TestNotificationChannelRoutes_NotConfigured(t *testing.T) {
	rt, db := newTestRouter(t) // no WithNotificationChannels
	cookie := loginTestSession(t, rt, db)

	tests := []struct {
		method, target, body string
	}{
		{http.MethodGet, "/api/v1/notification-channels", ""},
		{http.MethodPost, "/api/v1/notification-channels", `{"name":"x","kind":"slack","notify_url":"https://example.com"}`},
		{http.MethodPut, "/api/v1/notification-channels/whatever", `{"name":"x","kind":"slack","notify_url":"https://example.com"}`},
		{http.MethodDelete, "/api/v1/notification-channels/whatever", ""},
		{http.MethodPost, "/api/v1/notification-channels/test", `{"kind":"slack","notify_url":"https://example.com"}`},
		{http.MethodPost, "/api/v1/notification-channels/whatever/test", ""},
		{http.MethodGet, "/api/v1/notification-channels/whatever/deliveries", ""},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, tt.method, tt.target, tt.body))
			if rec.Code != http.StatusNotImplemented {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusNotImplemented, rec.Body.String())
			}
		})
	}
}

func TestHandleCreateNotificationChannel_Success(t *testing.T) {
	noNotifyDNS(t)
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"Team Slack","kind":"slack","notify_url":"https://hooks.slack.com/x"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID == "" {
		t.Error("ID is empty, want a server-generated ID")
	}
	if got.Name != "Team Slack" || got.Kind != "slack" || got.NotifyURL != "https://hooks.slack.com/x" || !got.Enabled {
		t.Errorf("got = %+v, want matching fields from the request body, Enabled defaulted true", got)
	}
}

func TestHandleCreateNotificationChannel_PushoverKindAccepted(t *testing.T) {
	noNotifyDNS(t)
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"My Phone","kind":"pushover","notify_url":"https://api.pushover.net/1/messages.json?token=app-token&user=user-key"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Kind != "pushover" {
		t.Errorf("Kind = %q, want pushover", got.Kind)
	}
}

func TestHandleCreateNotificationChannel_NewKindsAccepted(t *testing.T) {
	noNotifyDNS(t)
	tests := []struct {
		kind      string
		notifyURL string
	}{
		{"resend", "https://api.resend.com/emails?key=re_secret&to=ops%40example.com"},
		{"ntfy", "https://ntfy.sh/my-topic"},
		{"gotify", "https://gotify.example.com/message?token=app-token"},
		{"mattermost", "https://mattermost.example.com/hooks/xyz"},
		{"lark", "https://open.larksuite.com/open-apis/bot/v2/hook/xyz"},
		{"rocketchat", "https://rocketchat.example.com/hooks/xyz"},
		{"opsgenie", "https://api.opsgenie.com/v2/alerts?key=og_secret"},
		{"webex", "https://webexapis.com/v1/webhooks/incoming/xyz"},
		{"googlechat", "https://chat.googleapis.com/v1/spaces/xyz/messages"},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			rt, db, _ := newTestRouterWithNotificationChannels(t)
			cookie := loginTestSession(t, rt, db)

			body := fmt.Sprintf(`{"name":"My Channel","kind":%q,"notify_url":%q}`, tt.kind, tt.notifyURL)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
			}

			var got notificationChannelResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Kind != tt.kind {
				t.Errorf("Kind = %q, want %q", got.Kind, tt.kind)
			}
		})
	}
}

// TestHandleCreateNotificationChannel_WebpushKind_EmptyNotifyURLAccepted
// is why webpush doesn't go through the table test above: every
// registered browser subscription is the destination, so unlike every
// other kind, an empty notify_url must be accepted rather than rejected.
func TestHandleCreateNotificationChannel_WebpushKind_EmptyNotifyURLAccepted(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"Browser push","kind":"webpush"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Kind != "webpush" || got.NotifyURL != "" {
		t.Errorf("got = %+v, want kind=webpush with an empty notify_url", got)
	}
}

func TestHandleCreateNotificationChannel_EnabledFalseRespected(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"Paused","kind":"generic","notify_url":"https://example.com","enabled":false}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Enabled {
		t.Error("Enabled = true, want false: enabled:false was explicit in the request")
	}
}

func TestHandleCreateNotificationChannel_ValidationFailures(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	tests := []struct {
		name string
		body string
	}{
		{"missing name", `{"kind":"slack","notify_url":"https://example.com"}`},
		{"missing notify_url", `{"name":"x","kind":"slack"}`},
		{"bad kind", `{"name":"x","kind":"bogus","notify_url":"https://example.com"}`},
		{"malformed body", `{not json`},
		{"interactive approvals on a generic channel", `{"name":"x","kind":"generic","notify_url":"https://example.com","interactive_approvals":true,"interactive_secret":"s"}`},
		{"interactive approvals with no secret", `{"name":"x","kind":"slack","notify_url":"https://example.com","interactive_approvals":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", tt.body))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

// TestHandleCreateNotificationChannel_InteractiveApprovals proves the
// secret is accepted and stored but never echoed back on the wire.
func TestHandleCreateNotificationChannel_InteractiveApprovals(t *testing.T) {
	noNotifyDNS(t)
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"Team Slack","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true,"interactive_secret":"shh"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.InteractiveApprovals || !got.HasInteractiveSecret {
		t.Errorf("got = %+v, want interactive_approvals and has_interactive_secret both true", got)
	}
	if strings.Contains(rec.Body.String(), "shh") {
		t.Error("response body must never echo the stored secret")
	}

	saved, err := adb.GetNotificationChannel(context.Background(), got.ID)
	if err != nil {
		t.Fatalf("GetNotificationChannel: %v", err)
	}
	if saved.InteractiveSecret != "shh" {
		t.Errorf("InteractiveSecret = %q, want %q", saved.InteractiveSecret, "shh")
	}
}

// TestHandleUpdateNotificationChannel_KeepsSecretWhenBlank proves a
// blank interactive_secret on update keeps the channel's existing one
// rather than clearing it (toChannel's own doc comment), so renaming a
// channel or toggling Enabled doesn't force resending the Slack signing
// secret or Discord public key every time.
func TestHandleUpdateNotificationChannel_KeepsSecretWhenBlank(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_1", Name: "Team Slack", Kind: alerting.NotifySlack,
		NotifyURL: "https://hooks.slack.com/services/x", Enabled: true,
		InteractiveApprovals: true, InteractiveSecret: "original-secret",
	}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}

	body := `{"name":"Team Slack (renamed)","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/notification-channels/chn_1", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	saved, err := adb.GetNotificationChannel(context.Background(), "chn_1")
	if err != nil {
		t.Fatalf("GetNotificationChannel: %v", err)
	}
	if saved.InteractiveSecret != "original-secret" {
		t.Errorf("InteractiveSecret = %q, want the original secret kept", saved.InteractiveSecret)
	}
	if saved.Name != "Team Slack (renamed)" {
		t.Errorf("Name = %q, want the renamed value to have applied", saved.Name)
	}
}

func TestHandleUpdateNotificationChannel_Success(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://example.com/typo")

	body := `{"name":"Team Slack (fixed)","kind":"slack","notify_url":"https://hooks.slack.com/services/real"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/notification-channels/chn_1", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID != "chn_1" || got.Name != "Team Slack (fixed)" || got.NotifyURL != "https://hooks.slack.com/services/real" {
		t.Errorf("got = %+v, want the updated fields with the same id", got)
	}
	if !got.Enabled {
		t.Error("Enabled = false, want true: enabled defaults true the same way create does")
	}
}

func TestHandleUpdateNotificationChannel_NotFound(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"x","kind":"slack","notify_url":"https://example.com"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/notification-channels/nonexistent", body))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleUpdateNotificationChannel_ValidationFailures(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://example.com")

	tests := []struct {
		name string
		body string
	}{
		{"missing name", `{"kind":"slack","notify_url":"https://example.com"}`},
		{"missing notify_url", `{"name":"x","kind":"slack"}`},
		{"bad kind", `{"name":"x","kind":"bogus","notify_url":"https://example.com"}`},
		{"malformed body", `{not json`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/notification-channels/chn_1", tt.body))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

// TestHandleUpdateNotificationChannel_RequiresWriteAbility checks the
// same ability gate handleCreateNotificationChannel's own route
// registration uses (AbilityWrite): a read-only token must be rejected,
// the same shape assertPlainWriteTokenForbidden (apps_test.go) uses for
// its own ability-gating checks.
func TestHandleUpdateNotificationChannel_RequiresWriteAbility(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://example.com")
	const plaintext = "read-only-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_ro", Name: "reader", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	body := `{"name":"x","kind":"slack","notify_url":"https://example.com"}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/notification-channels/chn_1", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

func TestHandleListNotificationChannels(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://a.example.com")
	seedNotificationChannel(t, adb, "chn_2", alerting.NotifyDiscord, "https://b.example.com")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []notificationChannelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d channels, want 2", len(got))
	}
}

func TestHandleDeleteNotificationChannel_Success(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://example.com")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/notification-channels/chn_1", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
}

func TestHandleDeleteNotificationChannel_NotFound(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/notification-channels/nonexistent", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestHandleDeleteNotificationChannel_ClearsAttachedAppTarget is the
// HTTP-level counterpart to the alerting package's own FK-clearing test.
func TestHandleDeleteNotificationChannel_ClearsAttachedAppTarget(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	rt.deployNotifyTargets = adb
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifySlack, "https://example.com")

	createBody := `{"channel_id":"chn_1","enabled":true}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploy-notify-targets", createBody))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create target status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var created deployTargetResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/notification-channels/chn_1", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete channel status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	got, err := adb.GetDeployTarget(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("GetDeployTarget() after channel delete error = %v, want the app's target row to still exist", err)
	}
	if got.ChannelID != "" {
		t.Errorf("ChannelID = %q, want empty after the channel it attached to was deleted", got.ChannelID)
	}
}

func TestHandleTestNotificationChannel_Success(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true") // receiver is an httptest server on loopback
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	var received int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	body := `{"kind":"generic","notify_url":"` + srv.URL + `"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/test", body))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if received != 1 {
		t.Errorf("receiver got %d requests, want 1", received)
	}
}

// 127.0.0.1:1 is this codebase's existing "deliberately unreachable"
// convention (internal/alerting/notify_test.go).
func TestHandleTestNotificationChannel_UnreachableURL_Fails(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"kind":"generic","notify_url":"http://127.0.0.1:1/hook"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/test", body))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadGateway, rec.Body.String())
	}
}

func TestHandleTestNotificationChannel_ValidationFailures(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	tests := []struct {
		name string
		body string
	}{
		{"missing notify_url", `{"kind":"slack"}`},
		{"bad kind", `{"kind":"bogus","notify_url":"https://example.com"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/test", tt.body))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

func TestHandleTestExistingNotificationChannel_Success(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true") // receiver is an httptest server on loopback
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	var received int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyGeneric, srv.URL)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/chn_1/test", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if received != 1 {
		t.Errorf("receiver got %d requests, want 1", received)
	}
}

func TestHandleTestExistingNotificationChannel_NotFound(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/ghost/test", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestHandleTestExistingNotificationChannel_RecordsDelivery proves a
// test-send against an already-saved channel writes a delivery-history
// row, not just a log line: the CLI/UI's own "when did this last work"
// question depends on that write actually happening.
func TestHandleTestExistingNotificationChannel_RecordsDelivery(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true") // receiver is an httptest server on loopback
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyGeneric, srv.URL)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/chn_1/test", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	deliveries, err := adb.ListNotificationDeliveries(t.Context(), "chn_1", 50, nil)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries() error = %v", err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("got %d deliveries, want 1", len(deliveries))
	}
	if deliveries[0].Trigger != "test" || !deliveries[0].Success {
		t.Errorf("delivery = %+v, want a successful test-trigger row", deliveries[0])
	}
}

// TestHandleTestExistingNotificationChannel_RecordsFailedDelivery proves
// a failed test-send still records a delivery row, with its error detail
// preserved: the whole point of delivery history is surfacing failures,
// not just successes.
func TestHandleTestExistingNotificationChannel_RecordsFailedDelivery(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyGeneric, "http://127.0.0.1:1/hook")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/chn_1/test", ""))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadGateway, rec.Body.String())
	}

	deliveries, err := adb.ListNotificationDeliveries(t.Context(), "chn_1", 50, nil)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries() error = %v", err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("got %d deliveries, want 1", len(deliveries))
	}
	if deliveries[0].Success || deliveries[0].Error == "" {
		t.Errorf("delivery = %+v, want a failed row with a non-empty error", deliveries[0])
	}
}

func TestToNotificationDeliveryResource_RetryKeepsFirstDelivery(t *testing.T) {
	first, err := alerting.NewRetryDeliveryID("ndl_first")
	if err != nil {
		t.Fatalf("first retry id: %v", err)
	}
	second, err := alerting.NewRetryDeliveryID(first)
	if err != nil {
		t.Fatalf("second retry id: %v", err)
	}
	for _, id := range []string{first, second} {
		if got := toNotificationDeliveryResource(alerting.NotificationDelivery{ID: id}).RetryOf; got != "ndl_first" {
			t.Errorf("RetryOf of %q = %q, want ndl_first", id, got)
		}
	}
	if got := toNotificationDeliveryResource(alerting.NotificationDelivery{ID: "ndl_first"}).RetryOf; got != "" {
		t.Errorf("RetryOf of a first attempt = %q, want empty", got)
	}
}

func TestHandleListNotificationDeliveries_NewestFirst(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyGeneric, "https://example.com")
	if err := adb.RecordNotificationDelivery(t.Context(), alerting.NotificationDelivery{ID: "ndl_1", ChannelID: "chn_1", Trigger: "deploy-succeeded", Success: true}); err != nil {
		t.Fatalf("seed delivery 1: %v", err)
	}
	if err := adb.RecordNotificationDelivery(t.Context(), alerting.NotificationDelivery{ID: "ndl_2", ChannelID: "chn_1", Trigger: "deploy-failed", Success: false, Error: "boom"}); err != nil {
		t.Fatalf("seed delivery 2: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels/chn_1/deliveries", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []notificationDeliveryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d deliveries, want 2", len(got))
	}
	if got[0].ID != "ndl_2" || got[1].ID != "ndl_1" {
		t.Errorf("got IDs [%s, %s], want [ndl_2, ndl_1] (newest first)", got[0].ID, got[1].ID)
	}
}

func TestHandleListNotificationDeliveries_ChannelNotFound(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels/ghost/deliveries", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleListNotificationDeliveries_InvalidLimit(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyGeneric, "https://example.com")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels/chn_1/deliveries?limit=0", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestNotificationChannelRoutes_RequireAuth(t *testing.T) {
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	_ = db

	tests := []struct {
		method, target string
	}{
		{http.MethodGet, "/api/v1/notification-channels"},
		{http.MethodPost, "/api/v1/notification-channels"},
		{http.MethodPut, "/api/v1/notification-channels/chn_1"},
		{http.MethodDelete, "/api/v1/notification-channels/chn_1"},
		{http.MethodPost, "/api/v1/notification-channels/test"},
		{http.MethodPost, "/api/v1/notification-channels/chn_1/test"},
		{http.MethodGet, "/api/v1/notification-channels/chn_1/deliveries"},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, nil))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestHandleCreateNotificationChannel_RejectsInternalURL(t *testing.T) {
	t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "")
	rt, db, _ := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)

	tests := []struct {
		name, body string
		wantCode   int
		wantText   string
	}{
		{"loopback", `{"name":"x","kind":"generic","notify_url":"http://127.0.0.1:9000/hook"}`, http.StatusBadRequest, "APP_NOTIFY_ALLOW_PRIVATE_NETWORKS"},
		{"private", `{"name":"x","kind":"slack","notify_url":"http://10.1.2.3/hook"}`, http.StatusBadRequest, "internal address"},
		{"not http", `{"name":"x","kind":"generic","notify_url":"ftp://example.com/x"}`, http.StatusBadRequest, "http or https"},
		{"email address untouched", `{"name":"x","kind":"email","notify_url":"ops@example.com"}`, http.StatusCreated, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels", tt.body))
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.wantCode, rec.Body.String())
			}
			if tt.wantText != "" && !strings.Contains(rec.Body.String(), tt.wantText) {
				t.Errorf("body %q missing %q", rec.Body.String(), tt.wantText)
			}
		})
	}
}

func TestRedactNotifyTarget(t *testing.T) {
	tests := []struct {
		name   string
		kind   alerting.NotifyKind
		target string
		want   string
	}{
		{"slack webhook", alerting.NotifySlack, "https://hooks.slack.com/services/T0/B0/secret", "https://hooks.slack.com/(hidden)"},
		{"telegram bot token", alerting.NotifyTelegram, "https://api.telegram.org/bot123:abc/sendMessage?chat_id=1", "https://api.telegram.org/(hidden)"},
		{"pagerduty routing key", alerting.NotifyPagerDuty, "R0UT1NGKEY", redactedNotifyTarget},
		{"email stays visible", alerting.NotifyEmail, "ops@example.com", "ops@example.com"},
		{"empty", alerting.NotifyWebpush, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactNotifyTarget(tt.kind, tt.target); got != tt.want {
				t.Errorf("redactNotifyTarget() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHandleListNotificationChannels_ReadTierDoesNotSeeSecrets(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	cookie := loginTestSession(t, rt, db)
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_secret", Name: "ops", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/T0/B0/topsecret", Enabled: true,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, requestWithReadScopedToken(t, db, httptest.NewRequest(http.MethodGet, "/api/v1/notification-channels", nil)))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "topsecret") {
		t.Errorf("read-tier list: status %d, body %s: must not contain the webhook secret", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/notification-channels", ""))
	if !strings.Contains(rec.Body.String(), "topsecret") {
		t.Errorf("root list lost the full URL: %s", rec.Body.String())
	}
}

// noNotifyDNS skips the guard's hostname lookup so a save-time test never
// waits on a real resolver (a slow or blocked one stalls the whole package).
func noNotifyDNS(t *testing.T) {
	t.Helper()
	t.Setenv(netguard.AllowPrivateEnv, "true")
}

func TestChatApprovalSetupNeedsRoot(t *testing.T) {
	noNotifyDNS(t)
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	seedNotificationChannel(t, adb, "chn_plain", alerting.NotifySlack, "https://hooks.slack.com/services/x")
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_live", Name: "Live", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/x",
		Enabled: true, InteractiveApprovals: true, InteractiveSecret: "orig",
	}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	writer := seedMatrixToken(t, db, "tok_w", []string{AbilityWrite})
	root := seedMatrixToken(t, db, "tok_r", []string{AbilityRoot})

	do := func(token, method, target, body string) int {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	on := `{"name":"x","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true,"interactive_secret":"s1"}`
	swapKey := `{"name":"x","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true,"interactive_secret":"s2"}`
	rename := `{"name":"renamed","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true}`

	if got := do(writer, http.MethodPost, "/api/v1/notification-channels", on); got != http.StatusForbidden {
		t.Errorf("write create with interactive on = %d, want 403", got)
	}
	if got := do(writer, http.MethodPut, "/api/v1/notification-channels/chn_plain", on); got != http.StatusForbidden {
		t.Errorf("write turning interactive on = %d, want 403", got)
	}
	if got := do(writer, http.MethodPut, "/api/v1/notification-channels/chn_live", swapKey); got != http.StatusForbidden {
		t.Errorf("write changing secret = %d, want 403", got)
	}
	if got := do(writer, http.MethodPut, "/api/v1/notification-channels/chn_live", rename); got != http.StatusOK {
		t.Errorf("write renaming = %d, want 200", got)
	}
	if got := do(root, http.MethodPut, "/api/v1/notification-channels/chn_plain", on); got != http.StatusOK {
		t.Errorf("root turning interactive on = %d, want 200", got)
	}
	if got := do(root, http.MethodPut, "/api/v1/notification-channels/chn_live", swapKey); got != http.StatusOK {
		t.Errorf("root changing secret = %d, want 200", got)
	}
}

func TestChatApprovalKindChangeNeedsRoot(t *testing.T) {
	noNotifyDNS(t)
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	seedNotificationChannel(t, adb, "chn_plain", alerting.NotifySlack, "https://hooks.slack.com/services/x")
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_live", Name: "Live", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/x",
		Enabled: true, InteractiveApprovals: true, InteractiveSecret: "orig",
	}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	writer := seedMatrixToken(t, db, "tok_w", []string{AbilityWrite})
	root := seedMatrixToken(t, db, "tok_r", []string{AbilityRoot})
	do := func(token, method, target, body string) int {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	key := strings.Repeat("ab", 32)
	toDiscord := `{"name":"x","kind":"discord","notify_url":"https://discord.com/api/webhooks/1/x","interactive_approvals":true,"interactive_secret":"` + key + `"}`
	toDiscordKeepKey := `{"name":"x","kind":"discord","notify_url":"https://discord.com/api/webhooks/1/x","interactive_approvals":true}`

	if got := do(writer, http.MethodPut, "/api/v1/notification-channels/chn_live", toDiscordKeepKey); got != http.StatusForbidden {
		t.Errorf("write changing kind = %d, want 403", got)
	}
	if got := do(root, http.MethodPut, "/api/v1/notification-channels/chn_live", toDiscordKeepKey); got != http.StatusBadRequest {
		t.Errorf("root changing kind keeping a non hex secret = %d, want 400", got)
	}
	if got := do(root, http.MethodPut, "/api/v1/notification-channels/chn_live", toDiscord); got != http.StatusOK {
		t.Errorf("root changing kind with a fresh key = %d, want 200", got)
	}
	if got := do(writer, http.MethodPut, "/api/v1/notification-channels/chn_plain", `{"name":"p","kind":"discord","notify_url":"https://discord.com/api/webhooks/1/x"}`); got != http.StatusOK {
		t.Errorf("write changing kind on a non interactive channel = %d, want 200", got)
	}
}

func TestChatApprovalKindURLShape(t *testing.T) {
	noNotifyDNS(t)
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	seedNotificationChannel(t, adb, "chn_plain", alerting.NotifySlack, "https://hooks.slack.com/services/x")
	root := seedMatrixToken(t, db, "tok_r", []string{AbilityRoot})
	do := func(method, target, body string) int {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+root)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	key := strings.Repeat("ab", 32)
	cases := map[string]string{
		"slack kind with a discord url": `{"name":"x","kind":"slack","notify_url":"https://discord.com/api/webhooks/1/x","interactive_approvals":true,"interactive_secret":"s"}`,
		"discord kind with a slack url": `{"name":"x","kind":"discord","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true,"interactive_secret":"` + key + `"}`,
		"discord kind with a short key": `{"name":"x","kind":"discord","notify_url":"https://discord.com/api/webhooks/1/x","interactive_approvals":true,"interactive_secret":"abc"}`,
		"slack kind with an other host": `{"name":"x","kind":"slack","notify_url":"https://example.com/services/x","interactive_approvals":true,"interactive_secret":"s"}`,
	}
	for name, body := range cases {
		if got := do(http.MethodPost, "/api/v1/notification-channels", body); got != http.StatusBadRequest {
			t.Errorf("create %s = %d, want 400", name, got)
		}
		if got := do(http.MethodPut, "/api/v1/notification-channels/chn_plain", body); got != http.StatusBadRequest {
			t.Errorf("update %s = %d, want 400", name, got)
		}
	}
}
