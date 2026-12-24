package api

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func slackCommand(secret, conversation, text string) *http.Request {
	body := url.Values{"command": {"/levelrail"}, "text": {text}, "channel_id": {conversation}, "user_name": {"alice"}}.Encode()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/slack/interactions", strings.NewReader(body))
	req.Header.Set("X-Slack-Request-Timestamp", ts)
	req.Header.Set("X-Slack-Signature", slackTestSignature(secret, ts, body))
	return req
}

func newChatCommandRouter(t *testing.T) (*Router, *store.DB) {
	t.Helper()
	rt, db, adb := newTestRouterForChatApprovals(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	seedInteractiveSlackChannel(t, adb, "s3cr3t")
	for _, name := range []string{"shop", "private"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: name, Image: "nginx:alpine", Port: 80}); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	return rt, db
}

func allowChatApps(t *testing.T, rt *Router, entries ...string) {
	t.Helper()
	raw := `["` + strings.Join(entries, `","`) + `"]`
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyChatCommandApps, []byte(raw), "test"); err != nil {
		t.Fatalf("allow apps: %v", err)
	}
}

func TestSlackCommand_ShowsOnlyAllowedApps(t *testing.T) {
	rt, db := newChatCommandRouter(t)

	rec := serve(rt, slackCommand("s3cr3t", "C1", "status shop"))
	if !strings.Contains(rec.Body.String(), "not available") {
		t.Fatalf("empty list must show nothing, got %s", rec.Body)
	}

	allowChatApps(t, rt, "chn_slack_test/C1/shop")
	rec = serve(rt, slackCommand("s3cr3t", "C1", "status shop"))
	if got := rec.Body.String(); !strings.Contains(got, "shop: ") || !strings.Contains(got, `"response_type":"ephemeral"`) {
		t.Fatalf("allowed app: %s", got)
	}
	for _, req := range []*http.Request{
		slackCommand("s3cr3t", "C1", "status private"),
		slackCommand("s3cr3t", "C1", "deploys private"),
		slackCommand("s3cr3t", "C2", "status shop"),
	} {
		if got := serve(rt, req).Body.String(); !strings.Contains(got, "not available") || strings.Contains(got, "private:") {
			t.Fatalf("must refuse: %s", got)
		}
	}
	if rec = serve(rt, slackCommand("wrong", "C1", "status shop")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d, want 401", rec.Code)
	}

	rows, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	refused, served := 0, 0
	for _, e := range rows {
		if e.Action == "chat.command.status" && e.StatusCode == http.StatusForbidden {
			refused++
		}
		if e.Action == "chat.command.status" && e.StatusCode == http.StatusOK {
			served++
		}
	}
	if served != 1 || refused != 3 {
		t.Fatalf("audit rows served=%d refused=%d", served, refused)
	}
}

func TestChatCommandApps_AddingNeedsConfirmAndMatchingOldValue(t *testing.T) {
	rt, db := newChatCommandRouter(t)
	cookie := loginTestSession(t, rt, db)
	put := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/runtime/chat.command_apps", strings.NewReader(body))
		req.AddCookie(cookie)
		return serve(rt, req).Code
	}
	const entry = `"value":["chn_slack_test/C1/shop"]`
	if code := put(`{` + entry + `}`); code != http.StatusBadRequest {
		t.Fatalf("unconfirmed add = %d, want 400", code)
	}
	if code := put(`{` + entry + `,"confirm_weakening":true,"expect_value":[]}`); code != http.StatusOK {
		t.Fatalf("confirmed add = %d, want 200", code)
	}
	if code := put(`{"value":["chn_slack_test/C1/private"],"confirm_weakening":true,"expect_value":[]}`); code != http.StatusConflict {
		t.Fatalf("stale old value = %d, want 409", code)
	}
}

func TestDiscordCommand_EphemeralAndFresh(t *testing.T) {
	rt, db, adb := newTestRouterForChatApprovals(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	seedInteractiveDiscordChannel(t, adb, hex.EncodeToString(pub))
	send := func(at time.Time) *httptest.ResponseRecorder {
		body := `{"type":2,"channel_id":"99","data":{"name":"levelrail","options":[{"type":1,"name":"status","options":[{"type":3,"name":"app","value":"shop"}]}]},"member":{"user":{"username":"bob"}}}`
		ts := fmt.Sprint(at.Unix())
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/discord/interactions", strings.NewReader(body))
		req.Header.Set("X-Signature-Timestamp", ts)
		req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(ed25519.Sign(priv, []byte(ts+body))))
		return serve(rt, req)
	}
	if got := send(time.Now()).Body.String(); !strings.Contains(got, `"flags":64`) || !strings.Contains(got, "not available") {
		t.Fatalf("discord reply: %s", got)
	}
	if code := send(time.Now().Add(-time.Hour)).Code; code != http.StatusUnauthorized {
		t.Fatalf("stale command = %d, want 401", code)
	}
}

func TestAppDelete_DropsChatGrants(t *testing.T) {
	rt, db := newChatCommandRouter(t)
	ctx := context.Background()
	allowChatApps(t, rt, "chn_slack_test/C1/shop", "chn_slack_test/C1/private")
	svc, err := db.GetDesiredService(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if got := rt.undoLostCategories(ctx, *svc); !slices.Contains(got, undoChatCommands) {
		t.Fatalf("will_not_restore = %v, want chat_commands", got)
	}
	cookie := loginTestSession(t, rt, db)
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/shop", nil)
	req.AddCookie(cookie)
	if rec := serve(rt, req); rec.Code >= http.StatusBadRequest {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body)
	}
	got := rt.runtimeSettings.List(ctx, runtimesettings.KeyChatCommandApps)
	if !slices.Equal(got, []string{"chn_slack_test/C1/private"}) {
		t.Fatalf("grants after delete = %v", got)
	}
}

func TestChatCommandRateLimits(t *testing.T) {
	rt, _ := newChatCommandRouter(t)
	rt.webhookRateLimit = newAPIRateLimiter(2)
	long := strings.Repeat("a", 5000)
	if _, app := parseChatCommandText("status " + long); len(app) != appwizard.MaxAppNameLen {
		t.Fatalf("app not capped: %d", len(app))
	}

	// Verified commands never drain the shared address bucket, only their own user's.
	for i, want := range []string{"Commands:", "Commands:", "Too many commands"} {
		if got := serve(rt, slackCommand("s3cr3t", "C1", "help")).Body.String(); !strings.Contains(got, want) {
			t.Fatalf("command %d: %s", i, got)
		}
	}
	if got := serve(rt, slackCommand("s3cr3t", "C2", "help")).Body.String(); !strings.Contains(got, "Commands:") {
		t.Fatalf("another conversation must still work: %s", got)
	}
	for i, want := range []int{http.StatusUnauthorized, http.StatusUnauthorized, http.StatusTooManyRequests} {
		if code := serve(rt, slackCommand("wrong", "C1", "help")).Code; code != want {
			t.Fatalf("bad signature %d = %d, want %d", i, code, want)
		}
	}
}

func TestSlackCommand_OneAppBacksSeveralChannels(t *testing.T) {
	rt, _ := newChatCommandRouter(t)
	adb, ok := rt.notificationChannels.(*alerting.DB)
	if !ok {
		t.Fatal("unexpected channel store")
	}
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_second", Name: "second", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/y",
		Enabled: true, InteractiveApprovals: true, InteractiveSecret: "s3cr3t",
	}); err != nil {
		t.Fatal(err)
	}
	allowChatApps(t, rt, "chn_second/C1/shop")
	if got := serve(rt, slackCommand("s3cr3t", "C1", "status shop")).Body.String(); !strings.Contains(got, "shop: ") {
		t.Fatalf("grant on the second channel: %s", got)
	}
}

func TestNotificationChannelProjectChange_NeedsRootWithApprovals(t *testing.T) {
	noNotifyDNS(t)
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{
		ID: "chn_scoped", Name: "x", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/x",
		Enabled: true, InteractiveApprovals: true, InteractiveSecret: "s1", ProjectID: "prj_a",
	}); err != nil {
		t.Fatal(err)
	}
	put := func(token, project string) int {
		body := `{"name":"x","kind":"slack","notify_url":"https://hooks.slack.com/services/x","interactive_approvals":true,"project_id":"` + project + `"}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/notification-channels/chn_scoped", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(rt, req).Code
	}
	writer := seedMatrixToken(t, db, "tok_w", []string{AbilityWrite})
	root := seedMatrixToken(t, db, "tok_r", []string{AbilityRoot})
	if got := put(writer, ""); got != http.StatusForbidden {
		t.Fatalf("writer clearing the project = %d, want 403", got)
	}
	if got := put(writer, "prj_a"); got != http.StatusOK {
		t.Fatalf("writer keeping the project = %d, want 200", got)
	}
	if got := put(root, ""); got != http.StatusOK {
		t.Fatalf("root clearing the project = %d, want 200", got)
	}
}
