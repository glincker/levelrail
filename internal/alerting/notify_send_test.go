package alerting

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNotifySendRedirectIsNotDelivered(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hook" {
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	}))
	defer srv.Close()

	if err := postJSON(context.Background(), &http.Client{}, srv.URL+"/hook", slackPayload{Text: "x"}); err == nil {
		t.Fatal("redirected send reported as delivered")
	}
}

func TestNotifySendTimesOut(t *testing.T) {
	t.Setenv(envNotifySendTimeout, "20ms")
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	if err := postJSONAttempt(context.Background(), &http.Client{}, srv.URL, []byte("{}"), ""); err == nil {
		t.Fatal("silent receiver did not time out")
	}
}

func TestLongNoticeFitsReceiverLimit(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var p pushoverPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		got = p.Message
	}))
	defer srv.Close()

	ev := Event{CustomText: strings.Repeat("é", 3000)}
	if err := notifyPushover(context.Background(), &http.Client{}, srv.URL+"?token=a&user=b", ev); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(got); n == 0 || n > pushoverMaxMessage {
		t.Fatalf("message length = %d", n)
	}
}

func TestLogLinesCannotPingChannel(t *testing.T) {
	ev := Event{Rule: Rule{NotifyKind: NotifySlack}, LogLines: []string{"GET /<!channel>"}}
	if got := summaryBody(ev); strings.Contains(got, "<!channel>") {
		t.Fatalf("mention syntax kept: %q", got)
	}
}
