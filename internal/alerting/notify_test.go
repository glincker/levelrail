package alerting

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/kit/netguard"
)

// TestMain shortens retry backoff and allows loopback receivers so the package's tests stay fast.
func TestMain(m *testing.M) {
	notifyRetryBaseDelay = time.Millisecond
	if err := os.Setenv(netguard.AllowPrivateEnv, "true"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestNewNotifier_DefaultClient_BlocksInternal(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	for _, target := range []string{srv.URL, "http://169.254.169.254/latest/meta-data/"} {
		r := Rule{ID: "r1", Name: "x", NotifyURL: target}
		err := NewNotifier(nil, nil, nil, r).Notify(context.Background(), Event{Rule: r})
		if !errors.Is(err, netguard.ErrBlockedAddress) {
			t.Fatalf("Notify(%s) error = %v, want netguard.ErrBlockedAddress", target, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("internal receiver got %d requests, want 0", hits.Load())
	}
}

func TestNotifyGeneric_PostsExpectedPayload(t *testing.T) {
	var gotBody genericPayload
	var gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	value := 95.5
	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, LastValue: &value, Firing: true}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}

	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody.RuleID != "r1" || gotBody.RuleName != "high cpu" || gotBody.ResourceID != "service:web" {
		t.Errorf("payload = %+v, missing expected identifying fields", gotBody)
	}
	if gotBody.Value == nil || *gotBody.Value != 95.5 {
		t.Errorf("payload.Value = %v, want 95.5", gotBody.Value)
	}
	if !gotBody.Firing {
		t.Error("payload.Firing = false, want true")
	}
}

func TestNotifySlack_PostsTextField(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifySlack}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}

	text, ok := got["text"].(string)
	if !ok || !strings.Contains(text, "high cpu") || !strings.Contains(text, "FIRING") {
		t.Errorf("Slack payload = %+v, want a text field mentioning the rule name and FIRING", got)
	}
}

func TestNotifyDiscord_PostsContentField(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "crashloop", Kind: KindCrashloop, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyDiscord}
	notifier := NewNotifier(nil, nil, nil, r)

	err := notifier.Notify(context.Background(), Event{Rule: r, LogLines: []string{"line 1", "line 2"}})
	if err != nil {
		t.Fatalf("Notify() error = %v", err)
	}

	content, ok := got["content"].(string)
	if !ok || !strings.Contains(content, "line 1") || !strings.Contains(content, "line 2") {
		t.Errorf("Discord payload = %+v, want content including the log lines", got)
	}
	// A log line can hold anything the app prints, "@everyone" included.
	if m, ok := got["allowed_mentions"].(map[string]any); !ok || !reflect.DeepEqual(m["parse"], []any{}) {
		t.Errorf("allowed_mentions = %v, want an empty list so nobody is pinged", got["allowed_mentions"])
	}
}

func TestNotify_ResolvedEvent(t *testing.T) {
	var gotBody genericPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !gotBody.Resolved {
		t.Error("payload.Resolved = false, want true")
	}
}

func TestNotify_NoURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "high cpu"}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when NotifyURL is empty")
	}
}

func TestNotify_ReceiverErrorStatus_Errors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when the receiver returns a non-2xx status")
	}
}

func TestNotify_TransientServerError_RetriesThenSucceeds(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) < notifyMaxAttempts {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v, want the last attempt (which succeeds) to win", err)
	}
	if got := attempts.Load(); got != notifyMaxAttempts {
		t.Errorf("attempts = %d, want exactly %d (fails until the last one)", got, notifyMaxAttempts)
	}
}

func TestNotify_PersistentServerError_RetriesExactlyMaxAttemptsThenFails(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Fatal("Notify() error = nil, want every attempt to fail against an always-502 receiver")
	}
	if got := attempts.Load(); got != notifyMaxAttempts {
		t.Errorf("attempts = %d, want exactly notifyMaxAttempts (%d), not fewer or unbounded", got, notifyMaxAttempts)
	}
}

func TestNotify_ClientErrorStatus_NeverRetried(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Fatal("Notify() error = nil, want an error for a 400 response")
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want exactly 1: a 400 is a permanent failure (bad payload/config), retrying it wastes time surfacing that", got)
	}
}

func TestNotify_TransportError_Retries(t *testing.T) {
	// A server that's already closed: every request fails at the
	// transport level (connection refused), never even reaching an HTTP
	// status, the other retryable case isRetryableNotifyError covers.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	url := srv.URL
	srv.Close()

	r := Rule{ID: "r1", NotifyURL: url}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Fatal("Notify() error = nil, want an error against a closed server")
	}
}

func TestNotify_ContextCanceledDuringBackoff_StopsRetrying(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	// A real, positive backoff (unlike TestMain's shrunk default) so
	// there's actually a window to cancel inside, proving the retry loop
	// honors ctx instead of blindly sleeping through it.
	notifyRetryBaseDelay = 50 * time.Millisecond
	defer func() { notifyRetryBaseDelay = time.Millisecond }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	r := Rule{ID: "r1", NotifyURL: srv.URL}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(ctx, Event{Rule: r}); err == nil {
		t.Fatal("Notify() error = nil, want an error once the context is canceled mid-backoff")
	}
	if got := attempts.Load(); got >= notifyMaxAttempts {
		t.Errorf("attempts = %d, want fewer than notifyMaxAttempts (%d): the context should have been canceled during the first backoff wait", got, notifyMaxAttempts)
	}
}

func TestNotifyTelegram_PostsChatIDAndText(t *testing.T) {
	var got telegramPayload
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL:  srv.URL + "/bot123456:ABC-DEF/sendMessage?chat_id=987654321",
		NotifyKind: NotifyTelegram,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotPath != "/bot123456:ABC-DEF/sendMessage" {
		t.Errorf("request path = %q, want the bot-token path preserved", gotPath)
	}
	if got.ChatID != "987654321" {
		t.Errorf("payload.ChatID = %q, want 987654321 (parsed from the notify_url's chat_id query param)", got.ChatID)
	}
	if !strings.Contains(got.Text, "high cpu") {
		t.Errorf("payload.Text = %q, want it to mention the rule name", got.Text)
	}
}

func TestNotifyTelegram_MissingChatID_Errors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "x", NotifyURL: srv.URL + "/bot123/sendMessage", NotifyKind: NotifyTelegram}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when notify_url has no chat_id query parameter")
	}
}

func TestNotifyTelegram_InvalidURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "://not a url", NotifyKind: NotifyTelegram}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error for an unparseable notify_url")
	}
}

func TestNotifyPushover_PostsTokenUserAndMessage(t *testing.T) {
	var got pushoverPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL:  srv.URL + "/1/messages.json?token=app-token-123&user=user-key-456",
		NotifyKind: NotifyPushover,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Token != "app-token-123" {
		t.Errorf("payload.Token = %q, want app-token-123 (parsed from the notify_url's token query param)", got.Token)
	}
	if got.User != "user-key-456" {
		t.Errorf("payload.User = %q, want user-key-456 (parsed from the notify_url's user query param)", got.User)
	}
	if !strings.Contains(got.Message, "high cpu") {
		t.Errorf("payload.Message = %q, want it to mention the rule name", got.Message)
	}
	if got.Title != "high cpu" {
		t.Errorf("payload.Title = %q, want the rule name", got.Title)
	}
}

func TestNotifyPushover_MissingCreds_Errors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	tests := []struct {
		name string
		url  string
	}{
		{"missing token", srv.URL + "/1/messages.json?user=user-key-456"},
		{"missing user", srv.URL + "/1/messages.json?token=app-token-123"},
		{"missing both", srv.URL + "/1/messages.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Rule{ID: "r1", Name: "x", NotifyURL: tt.url, NotifyKind: NotifyPushover}
			notifier := NewNotifier(nil, nil, nil, r)

			if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
				t.Error("Notify() error = nil, want an error when notify_url is missing token or user")
			}
		})
	}
}

func TestNotifyPushover_InvalidURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "://not a url", NotifyKind: NotifyPushover}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error for an unparseable notify_url")
	}
}

func withPagerDutyEventsURL(t *testing.T, url string) {
	t.Helper()
	original := pagerDutyEventsURL
	pagerDutyEventsURL = url
	t.Cleanup(func() { pagerDutyEventsURL = original })
}

func TestNotifyPagerDuty_PostsRoutingKeyAndSummary(t *testing.T) {
	var got pagerDutyPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	withPagerDutyEventsURL(t, srv.URL)

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL: "routing-key-123", NotifyKind: NotifyPagerDuty,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.RoutingKey != "routing-key-123" {
		t.Errorf("payload.RoutingKey = %q, want routing-key-123", got.RoutingKey)
	}
	if got.EventAction != "trigger" {
		t.Errorf("payload.EventAction = %q, want trigger", got.EventAction)
	}
	if !strings.Contains(got.Payload.Summary, "high cpu") {
		t.Errorf("payload.Payload.Summary = %q, want it to mention the rule name", got.Payload.Summary)
	}
	if got.Payload.Source != "service:web" {
		t.Errorf("payload.Payload.Source = %q, want the resource id", got.Payload.Source)
	}
	if got.Payload.Severity != "critical" {
		t.Errorf("payload.Payload.Severity = %q, want critical for a firing event", got.Payload.Severity)
	}
}

func TestNotifyPagerDuty_ResolvedEvent_SeverityInfo(t *testing.T) {
	var got pagerDutyPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	withPagerDutyEventsURL(t, srv.URL)

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: "routing-key-123", NotifyKind: NotifyPagerDuty}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Payload.Severity != "info" {
		t.Errorf("payload.Payload.Severity = %q, want info for a resolved event", got.Payload.Severity)
	}
}

func TestNotifyPagerDuty_MissingRoutingKey_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyKind: NotifyPagerDuty}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when notify_url (routing key) is empty")
	}
}

func TestNotifyTeams_PostsMessageCard(t *testing.T) {
	var got teamsPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "crashloop", Kind: KindCrashloop, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyTeams}
	notifier := NewNotifier(nil, nil, nil, r)

	err := notifier.Notify(context.Background(), Event{Rule: r, LogLines: []string{"line 1", "line 2"}})
	if err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Type != "MessageCard" {
		t.Errorf("payload.Type = %q, want MessageCard", got.Type)
	}
	if !strings.Contains(got.Text, "line 1") || !strings.Contains(got.Text, "line 2") {
		t.Errorf("payload.Text = %q, want it to include the log lines", got.Text)
	}
}

func TestNotifyTeams_NoURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyKind: NotifyTeams}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when notify_url is empty")
	}
}

func TestNewNotifier_Email_NoSMTPConfigured_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: "ops@example.com", NotifyKind: NotifyEmail}
	notifier := NewNotifier(nil, nil, nil, r) // no email.Sender

	err := notifier.Notify(context.Background(), Event{Rule: r})
	if err == nil {
		t.Fatal("Notify() error = nil, want a clear 'not configured' error when no email capability is set up")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Errorf("error = %q, want it to say email is not configured", err.Error())
	}
}

func mustSMTPSender(t *testing.T, cfg email.SMTPConfig) email.Sender {
	t.Helper()
	sender, err := email.NewSender(email.Config{Backend: email.BackendSMTP, SMTP: &cfg})
	if err != nil {
		t.Fatalf("email.NewSender() error = %v", err)
	}
	return sender
}

func TestNewNotifier_Email_NoDestinationAddress_Errors(t *testing.T) {
	sender := mustSMTPSender(t, email.SMTPConfig{Addr: "smtp.example.com:587", Host: "smtp.example.com", From: "alerts@example.com"})
	r := Rule{ID: "r1", Name: "high cpu", NotifyKind: NotifyEmail} // NotifyURL (the "to" address) left empty
	notifier := NewNotifier(nil, sender, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when no destination address is configured")
	}
}

func TestNewNotifier_Email_UnreachableServer_ErrorPropagates(t *testing.T) {
	// Proves emailNotifier wraps Send's error instead of swallowing a connection failure.
	sender := mustSMTPSender(t, email.SMTPConfig{Addr: "127.0.0.1:1", Host: "127.0.0.1", From: "alerts@example.com"})
	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: "ops@example.com", NotifyKind: NotifyEmail}
	notifier := NewNotifier(nil, sender, nil, r)

	err := notifier.Notify(context.Background(), Event{Rule: r})
	if err == nil {
		t.Fatal("Notify() error = nil, want an error when the SMTP server is unreachable")
	}
	if !strings.Contains(err.Error(), "send email") {
		t.Errorf("error = %q, want it wrapped with \"send email\"", err.Error())
	}
}

// fakeEmailSender.Send returns errs[N-1] on attempt N, then nil, to script fail-then-succeed sequences.
type fakeEmailSender struct {
	errs     []error
	attempts atomic.Int32
}

func (f *fakeEmailSender) Send(_ context.Context, _, _, _ string) error {
	n := f.attempts.Add(1)
	if int(n) <= len(f.errs) {
		return f.errs[n-1]
	}
	return nil
}

func TestSendEmailWithRetry_TransientSMTPError_RetriesThenSucceeds(t *testing.T) {
	// 421: SMTP's "service not available, try again later" - a transient
	// 4xx negative completion, the SMTP analogue of an HTTP 503.
	transient := &textproto.Error{Code: 421, Msg: "service not available"}
	sender := &fakeEmailSender{errs: []error{transient, transient}}

	err := sendEmailWithRetry(context.Background(), sender, "ops@example.com", "subject", "body")
	if err != nil {
		t.Fatalf("sendEmailWithRetry() error = %v, want the third attempt (which succeeds) to win", err)
	}
	if got := sender.attempts.Load(); got != notifyMaxAttempts {
		t.Errorf("attempts = %d, want exactly %d (fails until the last one)", got, notifyMaxAttempts)
	}
}

func TestSendEmailWithRetry_PersistentTransientSMTPError_RetriesExactlyMaxAttemptsThenFails(t *testing.T) {
	transient := &textproto.Error{Code: 450, Msg: "mailbox busy"}
	sender := &fakeEmailSender{errs: []error{transient, transient, transient, transient, transient}}

	err := sendEmailWithRetry(context.Background(), sender, "ops@example.com", "subject", "body")
	if err == nil {
		t.Fatal("sendEmailWithRetry() error = nil, want every attempt to fail against an always-450 sender")
	}
	if got := sender.attempts.Load(); got != notifyMaxAttempts {
		t.Errorf("attempts = %d, want exactly notifyMaxAttempts (%d), not fewer or unbounded", got, notifyMaxAttempts)
	}
}

func TestSendEmailWithRetry_PermanentSMTPError_NeverRetried(t *testing.T) {
	// 550: SMTP's "mailbox unavailable" - a permanent 5xx negative
	// completion (bad recipient), the SMTP analogue of an HTTP 400: no
	// number of retries fixes a nonexistent mailbox.
	permanent := &textproto.Error{Code: 550, Msg: "mailbox unavailable"}
	sender := &fakeEmailSender{errs: []error{permanent}}

	err := sendEmailWithRetry(context.Background(), sender, "ops@example.com", "subject", "body")
	if err == nil {
		t.Fatal("sendEmailWithRetry() error = nil, want an error for a 550 response")
	}
	if got := sender.attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want exactly 1: a 550 is a permanent failure (bad recipient), retrying it wastes time surfacing that", got)
	}
}

func TestSendEmailWithRetry_TransportError_Retries(t *testing.T) {
	// A plain error with no textproto.Error inside it: a dial failure, a
	// DNS lookup failure, or any non-SMTP backend's error (SES), the
	// other retryable case isRetryableEmailError covers.
	transport := errors.New("dial tcp: connection refused")
	sender := &fakeEmailSender{errs: []error{transport, transport}}

	err := sendEmailWithRetry(context.Background(), sender, "ops@example.com", "subject", "body")
	if err != nil {
		t.Fatalf("sendEmailWithRetry() error = %v, want the third attempt (which succeeds) to win", err)
	}
	if got := sender.attempts.Load(); got != notifyMaxAttempts {
		t.Errorf("attempts = %d, want exactly %d (fails until the last one)", got, notifyMaxAttempts)
	}
}

func TestSendEmailWithRetry_ContextCanceledDuringBackoff_StopsRetrying(t *testing.T) {
	transient := &textproto.Error{Code: 421, Msg: "service not available"}
	sender := &fakeEmailSender{errs: []error{transient, transient, transient}}

	// A real, positive backoff (unlike TestMain's shrunk default) so
	// there's actually a window to cancel inside, proving the retry loop
	// honors ctx instead of blindly sleeping through it.
	notifyRetryBaseDelay = 50 * time.Millisecond
	defer func() { notifyRetryBaseDelay = time.Millisecond }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	err := sendEmailWithRetry(ctx, sender, "ops@example.com", "subject", "body")
	if err == nil {
		t.Fatal("sendEmailWithRetry() error = nil, want an error once the context is canceled mid-backoff")
	}
	if got := sender.attempts.Load(); got >= notifyMaxAttempts {
		t.Errorf("attempts = %d, want fewer than notifyMaxAttempts (%d): the context should have been canceled during the first backoff wait", got, notifyMaxAttempts)
	}
}

func TestNotifyMattermost_PostsTextField(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyMattermost}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}

	text, ok := got["text"].(string)
	if !ok || !strings.Contains(text, "high cpu") || !strings.Contains(text, "FIRING") {
		t.Errorf("Mattermost payload = %+v, want a text field mentioning the rule name and FIRING", got)
	}
}

func TestNotifyLark_PostsMsgTypeAndContent(t *testing.T) {
	var got larkPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyLark}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.MsgType != "text" {
		t.Errorf("payload.MsgType = %q, want text", got.MsgType)
	}
	if !strings.Contains(got.Content.Text, "high cpu") {
		t.Errorf("payload.Content.Text = %q, want it to mention the rule name", got.Content.Text)
	}
}

func TestNotifyGotify_PostsTitleMessageAndToken(t *testing.T) {
	var got gotifyPayload
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL: srv.URL + "/message?token=app-token-123", NotifyKind: NotifyGotify,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotPath != "/message?token=app-token-123" {
		t.Errorf("request URI = %q, want the token query parameter preserved", gotPath)
	}
	if got.Title != "high cpu" {
		t.Errorf("payload.Title = %q, want the rule name", got.Title)
	}
	if !strings.Contains(got.Message, "high cpu") {
		t.Errorf("payload.Message = %q, want it to mention the rule name", got.Message)
	}
	if got.Priority != 5 {
		t.Errorf("payload.Priority = %d, want 5 for a firing event", got.Priority)
	}
}

func TestNotifyGotify_ResolvedEvent_LowerPriority(t *testing.T) {
	var got gotifyPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: srv.URL + "/message?token=x", NotifyKind: NotifyGotify}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Priority != 2 {
		t.Errorf("payload.Priority = %d, want 2 for a resolved event", got.Priority)
	}
}

func TestNotifyNtfy_PostsTitleAndMessage_NoAuthHeaderWhenNoToken(t *testing.T) {
	var got ntfyPayload
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL: srv.URL + "/my-topic", NotifyKind: NotifyNtfy,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotAuth != "" {
		t.Errorf("Authorization header = %q, want none when notify_url carries no auth token", gotAuth)
	}
	if got.Title != "high cpu" {
		t.Errorf("payload.Title = %q, want the rule name", got.Title)
	}
	if !strings.Contains(got.Message, "high cpu") {
		t.Errorf("payload.Message = %q, want it to mention the rule name", got.Message)
	}
	if got.Priority != 4 {
		t.Errorf("payload.Priority = %d, want 4 for a firing event", got.Priority)
	}
}

func TestNotifyNtfy_AuthTokenMovedToHeaderAndStrippedFromURL(t *testing.T) {
	var got ntfyPayload
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.RequestURI()
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{
		ID: "r1", Name: "high cpu", NotifyURL: srv.URL + "/my-topic?auth=tk_secret", NotifyKind: NotifyNtfy,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotAuth != "Bearer tk_secret" {
		t.Errorf("Authorization header = %q, want Bearer tk_secret", gotAuth)
	}
	if gotPath != "/" {
		t.Errorf("request URI = %q, want the server root with the auth query parameter stripped", gotPath)
	}
	if got.Topic != "my-topic" {
		t.Errorf("payload.Topic = %q, want the topic from the notify_url path", got.Topic)
	}
	if got.Priority != 3 {
		t.Errorf("payload.Priority = %d, want 3 for a resolved event", got.Priority)
	}
}

func TestNotifyNtfy_InvalidURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "://not a url", NotifyKind: NotifyNtfy}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error for an unparseable notify_url")
	}
}

func TestNotifyResend_PostsAuthHeaderAndPayload(t *testing.T) {
	var got resendPayload
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	original := resendAPIURL
	resendAPIURL = srv.URL
	t.Cleanup(func() { resendAPIURL = original })

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL:  "https://api.resend.com/emails?key=re_secret123&to=ops%40example.com",
		NotifyKind: NotifyResend,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotAuth != "Bearer re_secret123" {
		t.Errorf("Authorization header = %q, want Bearer re_secret123", gotAuth)
	}
	if len(got.To) != 1 || got.To[0] != "ops@example.com" {
		t.Errorf("payload.To = %v, want [ops@example.com]", got.To)
	}
	if got.From != resendDefaultFrom {
		t.Errorf("payload.From = %q, want the default sandbox sender %q when no from param is given", got.From, resendDefaultFrom)
	}
	if !strings.Contains(got.Subject, "high cpu") {
		t.Errorf("payload.Subject = %q, want it to mention the rule name", got.Subject)
	}
}

func TestNotifyResend_CustomFromParam(t *testing.T) {
	var got resendPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	original := resendAPIURL
	resendAPIURL = srv.URL
	t.Cleanup(func() { resendAPIURL = original })

	r := Rule{
		ID: "r1", Name: "x",
		NotifyURL:  "https://api.resend.com/emails?key=re_secret&to=ops%40example.com&from=alerts%40example.com",
		NotifyKind: NotifyResend,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.From != "alerts@example.com" {
		t.Errorf("payload.From = %q, want the explicit from param", got.From)
	}
}

func TestNotifyResend_ResolvedEvent_SubjectMarksResolved(t *testing.T) {
	var got resendPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	original := resendAPIURL
	resendAPIURL = srv.URL
	t.Cleanup(func() { resendAPIURL = original })

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: "https://api.resend.com/emails?key=k&to=ops%40example.com", NotifyKind: NotifyResend}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !strings.Contains(got.Subject, "RESOLVED") {
		t.Errorf("payload.Subject = %q, want it to mention RESOLVED", got.Subject)
	}
}

func TestNotifyResend_MissingCreds_Errors(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{"missing key", "https://api.resend.com/emails?to=ops%40example.com"},
		{"missing to", "https://api.resend.com/emails?key=re_secret"},
		{"missing both", "https://api.resend.com/emails"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Rule{ID: "r1", Name: "x", NotifyURL: tt.url, NotifyKind: NotifyResend}
			notifier := NewNotifier(nil, nil, nil, r)

			if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
				t.Error("Notify() error = nil, want an error when notify_url is missing key or to")
			}
		})
	}
}

func TestNotifyResend_InvalidURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "://not a url", NotifyKind: NotifyResend}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error for an unparseable notify_url")
	}
}

func TestNotifyRocketChat_PostsTextAliasAndEmoji(t *testing.T) {
	var got rocketChatPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyRocketChat}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !strings.Contains(got.Text, "high cpu") {
		t.Errorf("payload.Text = %q, want it to mention the rule name", got.Text)
	}
	if got.Alias != "Levelrail" {
		t.Errorf("payload.Alias = %q, want Levelrail", got.Alias)
	}
	if got.Emoji != ":rotating_light:" {
		t.Errorf("payload.Emoji = %q, want :rotating_light: for a firing event", got.Emoji)
	}
}

func TestNotifyRocketChat_ResolvedEvent_DifferentEmoji(t *testing.T) {
	var got rocketChatPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: srv.URL, NotifyKind: NotifyRocketChat}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Emoji != ":white_check_mark:" {
		t.Errorf("payload.Emoji = %q, want :white_check_mark: for a resolved event", got.Emoji)
	}
}

func TestNotifyWebex_PostsMarkdownField(t *testing.T) {
	var got webexPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyWebex}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !strings.Contains(got.Markdown, "high cpu") {
		t.Errorf("payload.Markdown = %q, want it to mention the rule name", got.Markdown)
	}
}

func TestNotifyGoogleChat_PostsTextField(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifyGoogleChat}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	text, ok := got["text"].(string)
	if !ok || !strings.Contains(text, "high cpu") {
		t.Errorf("Google Chat payload = %+v, want a text field mentioning the rule name", got)
	}
}

func withOpsgenieAPIURL(t *testing.T, url string) {
	t.Helper()
	original := opsgenieAPIURL
	opsgenieAPIURL = url
	t.Cleanup(func() { opsgenieAPIURL = original })
}

func TestNotifyOpsgenie_PostsAuthHeaderAndPayload(t *testing.T) {
	var got opsgeniePayload
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	withOpsgenieAPIURL(t, srv.URL)

	r := Rule{
		ID: "r1", Name: "high cpu", Kind: KindThreshold, ResourceID: "service:web",
		NotifyURL: "https://api.opsgenie.com/v2/alerts?key=og_secret123", NotifyKind: NotifyOpsgenie,
	}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if gotAuth != "GenieKey og_secret123" {
		t.Errorf("Authorization header = %q, want GenieKey og_secret123", gotAuth)
	}
	if got.Message != "high cpu" {
		t.Errorf("payload.Message = %q, want the rule name", got.Message)
	}
	if !strings.Contains(got.Description, "high cpu") {
		t.Errorf("payload.Description = %q, want it to mention the rule name", got.Description)
	}
	if got.Priority != "P1" {
		t.Errorf("payload.Priority = %q, want P1 for a firing event", got.Priority)
	}
}

func TestNotifyOpsgenie_ResolvedEvent_LowerPriority(t *testing.T) {
	var got opsgeniePayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	withOpsgenieAPIURL(t, srv.URL)

	r := Rule{ID: "r1", Name: "high cpu", NotifyURL: "https://api.opsgenie.com/v2/alerts?key=og_secret", NotifyKind: NotifyOpsgenie}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.Priority != "P5" {
		t.Errorf("payload.Priority = %q, want P5 for a resolved event", got.Priority)
	}
}

func TestNotifyOpsgenie_MissingKey_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "https://api.opsgenie.com/v2/alerts", NotifyKind: NotifyOpsgenie}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error when notify_url is missing the key query parameter")
	}
}

func TestNotifyOpsgenie_InvalidURL_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "x", NotifyURL: "://not a url", NotifyKind: NotifyOpsgenie}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("Notify() error = nil, want an error for an unparseable notify_url")
	}
}

func TestNewNotifier_AllValidKinds_Recognized(t *testing.T) {
	kinds := []NotifyKind{
		NotifyGeneric, NotifySlack, NotifyDiscord, NotifyTelegram, NotifyPushover,
		NotifyPagerDuty, NotifyTeams, NotifyMattermost, NotifyLark, NotifyGotify,
		NotifyRocketChat, NotifyWebex, NotifyGoogleChat,
	}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			notifyURL := srv.URL
			switch kind {
			case NotifyTelegram:
				notifyURL = srv.URL + "?chat_id=1"
			case NotifyPushover:
				notifyURL = srv.URL + "?token=t&user=u"
			case NotifyPagerDuty:
				notifyURL = "routing-key"
			case NotifyGotify:
				notifyURL = srv.URL + "?token=t"
			}
			r := Rule{ID: "r1", Name: "x", NotifyURL: notifyURL, NotifyKind: kind}
			if kind == NotifyPagerDuty {
				withPagerDutyEventsURL(t, srv.URL)
			}
			notifier := NewNotifier(nil, nil, nil, r)
			if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
				t.Errorf("Notify() error = %v for kind %q", err, kind)
			}
		})
	}
}

// fakePushSender records each call and can be told to fail.
type fakePushSender struct {
	err      error
	title    string
	body     string
	called   int
	audience PushAudience
}

func (f *fakePushSender) Send(_ context.Context, title, body string, aud PushAudience) error {
	f.called++
	f.audience = aud
	f.title, f.body = title, body
	return f.err
}

func TestNewNotifier_Webpush_Success(t *testing.T) {
	sender := &fakePushSender{}
	r := Rule{ID: "r1", Name: "high cpu", NotifyKind: NotifyWebpush}
	notifier := NewNotifier(nil, nil, sender, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if sender.called != 1 {
		t.Fatalf("PushSender.Send called %d times, want 1", sender.called)
	}
	if !strings.Contains(sender.title, "high cpu") {
		t.Errorf("title = %q, want it to include the rule name", sender.title)
	}
}

func TestNewNotifier_Webpush_Resolved_TitleSaysResolved(t *testing.T) {
	sender := &fakePushSender{}
	r := Rule{ID: "r1", Name: "high cpu", NotifyKind: NotifyWebpush}
	notifier := NewNotifier(nil, nil, sender, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r, Resolved: true}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !strings.Contains(sender.title, "RESOLVED") {
		t.Errorf("title = %q, want it to say RESOLVED", sender.title)
	}
}

func TestNewNotifier_Webpush_NotConfigured_Errors(t *testing.T) {
	r := Rule{ID: "r1", Name: "high cpu", NotifyKind: NotifyWebpush}
	notifier := NewNotifier(nil, nil, nil, r) // no PushSender

	err := notifier.Notify(context.Background(), Event{Rule: r})
	if err == nil {
		t.Fatal("Notify() error = nil, want a clear 'not configured' error when no browser has registered")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Errorf("error = %q, want it to say browser push is not configured", err.Error())
	}
}

func TestNewNotifier_Webpush_SendError_Propagates(t *testing.T) {
	sender := &fakePushSender{err: errors.New("boom")}
	r := Rule{ID: "r1", Name: "high cpu", NotifyKind: NotifyWebpush}
	notifier := NewNotifier(nil, nil, sender, r)

	err := notifier.Notify(context.Background(), Event{Rule: r})
	if err == nil {
		t.Fatal("Notify() error = nil, want the PushSender's own error to propagate")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error = %q, want it to wrap the underlying send error", err.Error())
	}
}

func TestNewNotifier_UnknownKind_FallsBackToGeneric(t *testing.T) {
	var got genericPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "x", NotifyURL: srv.URL, NotifyKind: "typo'd-kind"}
	notifier := NewNotifier(nil, nil, nil, r)

	if err := notifier.Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.RuleID != "r1" {
		t.Errorf("payload = %+v, want the generic shape (unknown NotifyKind falls back to generic)", got)
	}
}

func TestNotifyTelegram_ForumTopicThread(t *testing.T) {
	var got telegramPayload
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	r := Rule{ID: "r1", Name: "x", Kind: KindThreshold, ResourceID: "service:web", NotifyKind: NotifyTelegram,
		NotifyURL: srv.URL + "/bot1:A/sendMessage?chat_id=-1001&message_thread_id=42"}
	if err := NewNotifier(nil, nil, nil, r).Notify(context.Background(), Event{Rule: r}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if got.ThreadID != 42 {
		t.Errorf("ThreadID = %d, want 42", got.ThreadID)
	}

	r.NotifyURL = srv.URL + "/bot1:A/sendMessage?chat_id=-1001&message_thread_id=abc"
	if err := NewNotifier(nil, nil, nil, r).Notify(context.Background(), Event{Rule: r}); err == nil {
		t.Error("a non numeric message_thread_id must fail")
	}
}
