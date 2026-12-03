package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestSignedCommitRequirement(t *testing.T) {
	signed := []byte(`{"ref":"refs/heads/main","after":"abc1","commits":[{"id":"abc1","verification":{"verified":true}}],"repository":{"full_name":"org/web"}}`)
	unsigned := []byte(`{"ref":"refs/heads/main","after":"abc2","commits":[{"id":"abc2","verification":{"verified":false}}],"repository":{"full_name":"org/web"}}`)
	absent := []byte(`{"ref":"refs/heads/main","after":"abc3","commits":[{"id":"abc3"}],"repository":{"full_name":"org/web"}}`)
	cases := []struct {
		name    string
		on      bool
		body    []byte
		ignored bool
	}{
		{"off accepts unsigned", false, unsigned, false},
		{"on accepts verified", true, signed, false},
		{"on refuses unverified", true, unsigned, true},
		{"on refuses missing flag", true, absent, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, _, gs := newWebhookQueueRouter(t)
			env := map[string]string{}
			if tc.on {
				env["APP_WEBHOOK_REQUIRE_SIGNED_COMMITS"] = "true"
			}
			rt.runtimeSettings = runtimesettings.New(nil, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			_, msg := rt.processGitPushWebhookPayload(context.Background(), "web", gs, tc.body, http.Header{})
			if got := strings.Contains(msg, "signed commits are required"); got != tc.ignored {
				t.Fatalf("ignored=%v want %v msg=%q", got, tc.ignored, msg)
			}
		})
	}
}
