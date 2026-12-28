package alerting

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppContextSuffix(t *testing.T) {
	ev := Event{Owner: "platform team", AppLinks: []string{"Runbook: https://wiki.example.com/web"}}
	want := "\nOwner: platform team\nRunbook: https://wiki.example.com/web"
	if got := appContextSuffix(ev); got != want {
		t.Errorf("appContextSuffix = %q, want %q", got, want)
	}
	ev.Resolved = true
	if got := appContextSuffix(ev); got != "" {
		t.Errorf("resolved appContextSuffix = %q, want empty", got)
	}
}

func TestAppContextSuffixNeutralizesPerChannel(t *testing.T) {
	ev := Event{Owner: "<!channel> @here", AppLinks: []string{"[docs](x): http://example.com"}}
	ev.Rule.NotifyKind = NotifySlack
	if got, want := appContextSuffix(ev), "\nOwner: &lt;!channel&gt; here\n[docs] (x): http://example.com"; got != want {
		t.Errorf("slack suffix = %q, want %q", got, want)
	}
}

func TestNotifyDiscordMutesOwnerMentions(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer srv.Close()
	ev := Event{Owner: "@everyone"}
	ev.Rule.NotifyKind = NotifyDiscord
	if err := notifyDiscord(context.Background(), srv.Client(), srv.URL, ev); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"allowed_mentions":{"parse":[]}`) {
		t.Errorf("discord body = %s", body)
	}
}
