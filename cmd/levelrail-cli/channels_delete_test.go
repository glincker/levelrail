package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_ChannelsDelete_NamesWhatGoesSilent(t *testing.T) {
	deleted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any
		switch r.URL.Path {
		case "/api/v1/apps":
			out = []apiclient.AppResource{{Name: "web"}, {Name: "locked"}}
		case "/api/v1/apps/web/alerts":
			// The server clears channel_id on delete, so a late read finds nothing.
			if !deleted {
				out = []apiclient.AlertRuleResource{{Name: "cpu", ChannelID: "chn_1"}, {Name: "other", ChannelID: "chn_2"}}
			}
		case "/api/v1/apps/web/deploy-notify-targets":
			out = []apiclient.DeployNotifyTargetResource{{ChannelID: "chn_1"}}
		case "/api/v1/alert-routes":
			out = []apiclient.AlertRoute{{Name: "critical", ChannelID: "chn_1"}}
		case "/api/v1/apps/locked/alerts":
			w.WriteHeader(http.StatusForbidden)
			return
		case "/api/v1/notification-channels/chn_1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	_, stderr := runCLIExpectOK(t, []string{"channels", "delete", "chn_1", "--api-url", srv.URL})
	if !deleted {
		t.Fatal("channel was not deleted")
	}
	for _, want := range []string{`alert rule "cpu" of web`, "deploy notices of web", `alert route "critical"`, "could not check alert rules of locked"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	}
	if strings.Contains(stderr, `"other"`) {
		t.Errorf("stderr names a rule of another channel: %q", stderr)
	}
}
