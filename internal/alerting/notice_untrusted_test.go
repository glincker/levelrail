package alerting

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendUntrustedNoticeChannelEscaping(t *testing.T) {
	t.Parallel()
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer srv.Close()
	d := &DeployDispatcher{db: newTestDeployNotifyDB(t), client: srv.Client()}
	c := NotificationChannel{Kind: NotifyDiscord, NotifyURL: srv.URL}
	if err := d.SendUntrustedNotice(context.Background(), c, "@everyone [x](http://example.com)"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"allowed_mentions":{"parse":[]}`) || strings.Contains(body, "](") {
		t.Errorf("discord body = %s", body)
	}

	got := neutralizeNotice(NotifySlack, "<!channel> <http://example.com|ok> @@here & more")
	if want := "&lt;!channel&gt; &lt;http://example.com|ok&gt; here &amp; more"; got != want {
		t.Errorf("slack = %q, want %q", got, want)
	}
	got = neutralizeNotice(NotifyTeams, "@Everyone <!here> <<! @**all** a@allison")
	if want := "Everyone < !here> << ! **all** a@allison"; got != want {
		t.Errorf("teams = %q, want %q", got, want)
	}
}
