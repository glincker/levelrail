package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

// newChannelCreateEchoServer starts a test server that decodes a create-channel
// request into gotBody and echoes it back as the created channel resource.
// gotPath may be nil when the caller doesn't need the request path.
func newChannelCreateEchoServer(t *testing.T, id string, gotBody *createNotificationChannelRequest, gotPath *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/attention/delivery" {
			http.NotFound(w, r)
			return
		}
		if gotPath != nil {
			*gotPath = r.URL.Path
		}
		if err := json.NewDecoder(r.Body).Decode(gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(notificationChannelResource{
			ID: id, Name: gotBody.Name, Kind: gotBody.Kind, NotifyURL: gotBody.NotifyURL, Enabled: *gotBody.Enabled,
		})
	}))
}

func TestRun_ChannelsList(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []notificationChannelResource{
		{ID: "chn_1", Name: "Team Slack", Kind: "slack", Enabled: true, CreatedAt: "2026-08-15T00:00:00Z"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"channels", "list", "--api-url", srv.URL})
	if gotPath != "/api/v1/notification-channels" {
		t.Errorf("path = %q, want /api/v1/notification-channels", gotPath)
	}
	if !strings.Contains(stdout, "chn_1") {
		t.Errorf("stdout = %q, want the channel id listed", stdout)
	}
}

func TestRun_ChannelsCreate_NotifyURL(t *testing.T) {
	var gotPath string
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, "chn_2", &gotBody, &gotPath)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"channels", "create", "--name", "Team Slack", "--kind", "slack",
		"--notify-url", "https://hooks.slack.com/x", "--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/notification-channels" {
		t.Errorf("path = %q, want /api/v1/notification-channels", gotPath)
	}
	if gotBody.Kind != "slack" || gotBody.NotifyURL != "https://hooks.slack.com/x" {
		t.Errorf("request body = %+v, want kind slack and the given notify_url", gotBody)
	}
	if gotBody.Enabled == nil || !*gotBody.Enabled {
		t.Errorf("request Enabled = %v, want true (default)", gotBody.Enabled)
	}
}

// TestRun_ChannelsCreate_PushoverFlags proves the two convenience flags
// build the same query-string notify_url the backend's
// parsePushoverCreds expects, without the caller hand-constructing it.
func TestRun_ChannelsCreate_PushoverFlags(t *testing.T) {
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, "chn_3", &gotBody, nil)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"channels", "create", "--name", "My Phone", "--kind", "pushover",
		"--pushover-user-key", "user-key-456", "--pushover-api-token", "app-token-123",
		"--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}

	parsed, err := url.Parse(gotBody.NotifyURL)
	if err != nil {
		t.Fatalf("parse built notify_url %q: %v", gotBody.NotifyURL, err)
	}
	if parsed.Scheme+"://"+parsed.Host+parsed.Path != pushoverEndpoint {
		t.Errorf("notify_url endpoint = %q, want %q", parsed.Scheme+"://"+parsed.Host+parsed.Path, pushoverEndpoint)
	}
	if parsed.Query().Get("token") != "app-token-123" {
		t.Errorf("notify_url token param = %q, want app-token-123", parsed.Query().Get("token"))
	}
	if parsed.Query().Get("user") != "user-key-456" {
		t.Errorf("notify_url user param = %q, want user-key-456", parsed.Query().Get("user"))
	}
}

// assertChannelsCreate runs "channels create" with flags against a fresh
// echo server and asserts the request body's kind and notify_url.
func assertChannelsCreate(t *testing.T, id string, flags []string, wantKind, wantNotifyURL string) {
	t.Helper()
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, id, &gotBody, nil)
	defer srv.Close()

	args := append(append([]string{"channels", "create"}, flags...), "--api-url", srv.URL)
	runCLIExpectOK(t, args)
	if gotBody.Kind != wantKind || gotBody.NotifyURL != wantNotifyURL {
		t.Errorf("request body = %+v, want kind %s and notify_url %s", gotBody, wantKind, wantNotifyURL)
	}
}

// TestRun_ChannelsCreate_PagerDutyRoutingKeyFlag proves
// --pagerduty-routing-key is sent through as notify_url unchanged, the
// backend's own convention for a pagerduty channel.
func TestRun_ChannelsCreate_PagerDutyRoutingKeyFlag(t *testing.T) {
	assertChannelsCreate(t, "chn_4",
		[]string{"--name", "Oncall", "--kind", "pagerduty", "--pagerduty-routing-key", "routing-key-789"},
		"pagerduty", "routing-key-789")
}

func TestRun_ChannelsCreate_TeamsWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_5",
		[]string{"--name", "Ops Teams", "--kind", "teams", "--notify-url", "https://example.webhook.office.com/x"},
		"teams", "https://example.webhook.office.com/x")
}

func TestRun_ChannelsCreate_MattermostWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_6",
		[]string{"--name", "Ops Mattermost", "--kind", "mattermost", "--notify-url", "https://mattermost.example.com/hooks/x"},
		"mattermost", "https://mattermost.example.com/hooks/x")
}

func TestRun_ChannelsCreate_LarkWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_7",
		[]string{"--name", "Ops Lark", "--kind", "lark", "--notify-url", "https://open.larksuite.com/open-apis/bot/v2/hook/x"},
		"lark", "https://open.larksuite.com/open-apis/bot/v2/hook/x")
}

func TestRun_ChannelsCreate_GotifyWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_8",
		[]string{"--name", "Ops Gotify", "--kind", "gotify", "--notify-url", "https://gotify.example.com/message?token=t"},
		"gotify", "https://gotify.example.com/message?token=t")
}

func TestRun_ChannelsCreate_NtfyWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_9",
		[]string{"--name", "Ops ntfy", "--kind", "ntfy", "--notify-url", "https://ntfy.sh/my-topic"},
		"ntfy", "https://ntfy.sh/my-topic")
}

func TestRun_ChannelsCreate_RocketChatWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_12",
		[]string{"--name", "Ops Rocket.Chat", "--kind", "rocketchat", "--notify-url", "https://rocketchat.example.com/hooks/x"},
		"rocketchat", "https://rocketchat.example.com/hooks/x")
}

func TestRun_ChannelsCreate_WebexWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_13",
		[]string{"--name", "Ops Webex", "--kind", "webex", "--notify-url", "https://webexapis.com/v1/webhooks/incoming/x"},
		"webex", "https://webexapis.com/v1/webhooks/incoming/x")
}

func TestRun_ChannelsCreate_GoogleChatWebhookURL(t *testing.T) {
	assertChannelsCreate(t, "chn_14",
		[]string{"--name", "Ops Google Chat", "--kind", "googlechat", "--notify-url", "https://chat.googleapis.com/v1/spaces/x/messages"},
		"googlechat", "https://chat.googleapis.com/v1/spaces/x/messages")
}

// TestRun_ChannelsCreate_ResendFlags checks --resend-* flags pack into notify_url, and an omitted --resend-from stays unset.
func TestRun_ChannelsCreate_ResendFlags(t *testing.T) {
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, "chn_10", &gotBody, nil)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"channels", "create", "--name", "Ops Email", "--kind", "resend",
		"--resend-api-key", "re_secret123", "--resend-to", "ops@example.com",
		"--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}

	parsed, err := url.Parse(gotBody.NotifyURL)
	if err != nil {
		t.Fatalf("parse built notify_url %q: %v", gotBody.NotifyURL, err)
	}
	if parsed.Scheme+"://"+parsed.Host+parsed.Path != resendEndpoint {
		t.Errorf("notify_url endpoint = %q, want %q", parsed.Scheme+"://"+parsed.Host+parsed.Path, resendEndpoint)
	}
	if parsed.Query().Get("key") != "re_secret123" {
		t.Errorf("notify_url key param = %q, want re_secret123", parsed.Query().Get("key"))
	}
	if parsed.Query().Get("to") != "ops@example.com" {
		t.Errorf("notify_url to param = %q, want ops@example.com", parsed.Query().Get("to"))
	}
	if parsed.Query().Has("from") {
		t.Errorf("notify_url from param = %q, want unset when --resend-from is omitted", parsed.Query().Get("from"))
	}
}

func TestRun_ChannelsCreate_ResendFromFlag(t *testing.T) {
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, "chn_11", &gotBody, nil)
	defer srv.Close()

	runCLIExpectOK(t, []string{
		"channels", "create", "--name", "Ops Email", "--kind", "resend",
		"--resend-api-key", "re_secret123", "--resend-to", "ops@example.com",
		"--resend-from", "alerts@example.com", "--api-url", srv.URL,
	})

	parsed, err := url.Parse(gotBody.NotifyURL)
	if err != nil {
		t.Fatalf("parse built notify_url %q: %v", gotBody.NotifyURL, err)
	}
	if parsed.Query().Get("from") != "alerts@example.com" {
		t.Errorf("notify_url from param = %q, want alerts@example.com", parsed.Query().Get("from"))
	}
}

// TestRun_ChannelsCreate_OpsgenieFlags checks --opsgenie-api-key packs into notify_url.
func TestRun_ChannelsCreate_OpsgenieFlags(t *testing.T) {
	var gotBody createNotificationChannelRequest
	srv := newChannelCreateEchoServer(t, "chn_15", &gotBody, nil)
	defer srv.Close()

	runCLIExpectOK(t, []string{
		"channels", "create", "--name", "Ops Opsgenie", "--kind", "opsgenie",
		"--opsgenie-api-key", "og_secret123", "--api-url", srv.URL,
	})

	parsed, err := url.Parse(gotBody.NotifyURL)
	if err != nil {
		t.Fatalf("parse built notify_url %q: %v", gotBody.NotifyURL, err)
	}
	if parsed.Scheme+"://"+parsed.Host+parsed.Path != opsgenieEndpoint {
		t.Errorf("notify_url endpoint = %q, want %q", parsed.Scheme+"://"+parsed.Host+parsed.Path, opsgenieEndpoint)
	}
	if parsed.Query().Get("key") != "og_secret123" {
		t.Errorf("notify_url key param = %q, want og_secret123", parsed.Query().Get("key"))
	}
}

func TestRun_ChannelsCreate_MissingDestination(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"channels", "create", "--name", "x", "--kind", "pushover"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--notify-url is required") {
		t.Errorf("stderr = %q, want a missing destination error", stderr.String())
	}
}

// newChannelUpdateEchoServer mirrors newChannelCreateEchoServer for PUT
// /api/v1/notification-channels/{id}, returning 200 OK with id preserved
// from the URL rather than freshly minted.
func newChannelUpdateEchoServer(t *testing.T, id string, gotBody *updateNotificationChannelRequest, gotPath *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		if gotPath != nil {
			*gotPath = r.URL.Path
		}
		if err := json.NewDecoder(r.Body).Decode(gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(notificationChannelResource{
			ID: id, Name: gotBody.Name, Kind: gotBody.Kind, NotifyURL: gotBody.NotifyURL, Enabled: *gotBody.Enabled,
		})
	}))
}

func TestRun_ChannelsUpdate_NotifyURL(t *testing.T) {
	var gotPath string
	var gotBody updateNotificationChannelRequest
	srv := newChannelUpdateEchoServer(t, "chn_2", &gotBody, &gotPath)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"channels", "update", "chn_2", "--name", "Team Slack (fixed)", "--kind", "slack",
		"--notify-url", "https://hooks.slack.com/services/real", "--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/notification-channels/chn_2" {
		t.Errorf("path = %q, want /api/v1/notification-channels/chn_2", gotPath)
	}
	if gotBody.Kind != "slack" || gotBody.NotifyURL != "https://hooks.slack.com/services/real" {
		t.Errorf("request body = %+v, want kind slack and the given notify_url", gotBody)
	}
	if gotBody.Enabled == nil || !*gotBody.Enabled {
		t.Errorf("request Enabled = %v, want true (default)", gotBody.Enabled)
	}
	if !strings.Contains(stdout.String(), `channel "Team Slack (fixed)" (id chn_2, kind slack) updated`) {
		t.Errorf("stdout = %q, want an update confirmation", stdout.String())
	}
}

func TestRun_ChannelsUpdate_Disabled(t *testing.T) {
	var gotBody updateNotificationChannelRequest
	srv := newChannelUpdateEchoServer(t, "chn_2", &gotBody, nil)
	defer srv.Close()

	runCLIExpectOK(t, []string{
		"channels", "update", "chn_2", "--name", "Paused", "--kind", "generic",
		"--notify-url", "https://example.com", "--disabled", "--api-url", srv.URL,
	})
	if gotBody.Enabled == nil || *gotBody.Enabled {
		t.Errorf("request Enabled = %v, want false: --disabled was passed", gotBody.Enabled)
	}
}

func TestRun_ChannelsUpdate_MissingDestination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"chn_1","name":"x","kind":"slack","notify_url":"https://hooks.slack.com/****"}]`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"channels", "update", "chn_1", "--kind", "pushover", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--notify-url is required") {
		t.Errorf("stderr = %q, want a missing destination error", stderr.String())
	}
}

func TestRun_ChannelsUpdate_OnlyDisabledKeepsDestination(t *testing.T) {
	var gotBody updateNotificationChannelRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"id":"chn_2","name":"Noisy","kind":"slack","notify_url":"https://hooks.slack.com/****","enabled":true,"project_id":"prj_1","message_template":"hi"}]`)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, `{"id":"chn_2"}`)
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"channels", "update", "chn_2", "--disabled", "--api-url", srv.URL})
	if gotBody.Name != "Noisy" || gotBody.Kind != "slack" || gotBody.NotifyURL != "https://hooks.slack.com/****" {
		t.Errorf("request = %+v, want stored name, kind and masked destination", gotBody)
	}
	if gotBody.Enabled == nil || *gotBody.Enabled || gotBody.ProjectID != "prj_1" || gotBody.MessageTemplate != "hi" {
		t.Errorf("request = %+v, want disabled with project and template kept", gotBody)
	}
}

func TestRun_ChannelsUpdate_MissingID(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"channels", "update", "--name", "x", "--kind", "slack", "--notify-url", "https://example.com"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitUsage, stderr.String())
	}
}

// assertChannelsPathMethod runs a "channels" subcommand against a
// no-content echo server and asserts the request method and path.
func assertChannelsPathMethod(t *testing.T, args []string, wantMethod, wantPath string) {
	t.Helper()
	srv, gotPath, gotMethod := newNoContentEchoServer(t)
	defer srv.Close()

	fullArgs := append(append([]string{}, args...), "--api-url", srv.URL)
	runCLIExpectOK(t, fullArgs)
	if *gotMethod != wantMethod || *gotPath != wantPath {
		t.Errorf("request = %s %s, want %s %s", *gotMethod, *gotPath, wantMethod, wantPath)
	}
}

func TestRun_ChannelsDelete(t *testing.T) {
	assertChannelsPathMethod(t, []string{"channels", "delete", "chn_1"},
		http.MethodDelete, "/api/v1/notification-channels/chn_1")
}

func TestRun_ChannelsTest(t *testing.T) {
	assertChannelsPathMethod(t, []string{"channels", "test", "chn_1"},
		http.MethodPost, "/api/v1/notification-channels/chn_1/test")
}

func TestRun_ChannelsDeliveries(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []notificationDeliveryResource{
		{ID: "ndl_1", ChannelID: "chn_1", Trigger: "deploy-failed", Success: false, Error: "boom", CreatedAt: "2026-08-15T00:00:00Z"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"channels", "deliveries", "chn_1", "--api-url", srv.URL})
	if gotPath != "/api/v1/notification-channels/chn_1/deliveries" {
		t.Errorf("path = %q, want /api/v1/notification-channels/chn_1/deliveries", gotPath)
	}
	if !strings.Contains(stdout, "deploy-failed") || !strings.Contains(stdout, "failed") || !strings.Contains(stdout, "boom") {
		t.Errorf("stdout = %q, want the trigger, status, and error listed", stdout)
	}
}

func TestRun_ChannelsDeliveries_LimitFlag(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]notificationDeliveryResource{})
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"channels", "deliveries", "chn_1", "--limit", "5", "--api-url", srv.URL})
	if gotQuery != "limit=5" {
		t.Errorf("query = %q, want limit=5", gotQuery)
	}
}

func TestRun_ChannelsDeliveries_Empty(t *testing.T) {
	srv := newListEchoServer(t, nil, []notificationDeliveryResource{})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"channels", "deliveries", "chn_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "no recorded deliveries") {
		t.Errorf("stdout = %q, want a no-deliveries message", stdout)
	}
}

func TestRun_Channels_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"channels", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stdout.String(), "channels list") || !strings.Contains(stdout.String(), "pushover") {
		t.Errorf("stdout = %q, want usage text mentioning pushover", stdout.String())
	}
}

func TestRun_ChannelsCreate_ServerWarnings(t *testing.T) {
	var put apiclient.UpdateAttentionDelivery
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/attention/delivery" && r.Method == http.MethodPut:
			_ = json.NewDecoder(r.Body).Decode(&put)
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/api/v1/attention/delivery":
			_, _ = io.WriteString(w, `{"channel_ids":["chn_gone"],"unrouted_channel_ids":["chn_new"]}`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"chn_new"}]`)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"chn_new","name":"Ops","kind":"slack","enabled":true}`)
		}
	}))
	defer srv.Close()
	args := []string{"channels", "create", "--name", "Ops", "--kind", "slack", "--notify-url", "https://hooks.slack.com/x", "--api-url", srv.URL}

	stdout, _ := runCLIExpectOK(t, args)
	if !strings.Contains(stdout, "attention notify set --enabled=true --channel chn_new") {
		t.Errorf("stdout = %q, want the next command", stdout)
	}
	if put.ChannelIDs != nil {
		t.Errorf("changed delivery without --server-warnings: %v", *put.ChannelIDs)
	}

	stdout, _ = runCLIExpectOK(t, append(args, "--server-warnings", "--json"))
	if !strings.Contains(stdout, `"sending"`) || put.ChannelIDs == nil || !slices.Equal(*put.ChannelIDs, []string{"chn_new"}) {
		t.Errorf("stdout = %q, put = %+v", stdout, put)
	}
}
