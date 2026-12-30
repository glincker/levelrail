package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelKindFromURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://hooks.slack.com/services/a/b/c":                "slack",
		"https://ptb.discord.com/api/webhooks/1/x":              "discord",
		"https://api.telegram.org/bot1:x/sendMessage?chat_id=1": "telegram",
		"https://api.telegram.org/file/x":                       "",
		"https://hooks.slack.com/other":                         "",
		"http://hooks.slack.com/services/a/b/c":                 "",
		"https://acme.zulipchat.com/api/v1/x":                   "",
	} {
		if got := channelKindFromURL(raw); got != want {
			t.Errorf("channelKindFromURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestRun_ChannelsCreateFromURL(t *testing.T) {
	const slack = "https://hooks.slack.com/services/T0/B0/s3cret"
	var sent string
	tested := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/test"):
			tested = true
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"ch_1","name":"slack","kind":"slack","notify_url":"` + slack + `"}`))
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"forbidden"}`))
		}
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name, stdin string
		args        []string
		terminal    bool
		wantCode    int
		wantTest    bool
		want        string
	}{
		{name: "argument", args: []string{slack}, wantCode: exitOK, want: "channels test ch_1"},
		{name: "stdin json", args: []string{"--notify-url-stdin", "--json"}, stdin: slack + "\n", wantCode: exitOK, want: `"kind": "slack"`},
		{name: "test accepted", args: []string{slack}, stdin: "y\n", terminal: true, wantCode: exitOK, wantTest: true, want: "test notification sent"},
		{name: "unknown host", args: []string{"https://chat.example.com/hooks/s3cret"}, wantCode: exitValidation, want: "pass --kind"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sent, tested = "", false
			oldAsks, oldIn := deployFixAsks, stdinSource
			t.Cleanup(func() { deployFixAsks, stdinSource = oldAsks, oldIn })
			deployFixAsks = func(_ io.Reader, _, jsonOut bool) bool { return tc.terminal && !jsonOut }
			stdinSource = strings.NewReader(tc.stdin)

			var out, errb bytes.Buffer
			code := run("levelrail-cli-test", append([]string{"channels", "create", "--api-url", srv.URL, "--token", "t"}, tc.args...), &out, &errb, envMap())
			all := out.String() + errb.String()
			if code != tc.wantCode || tested != tc.wantTest || !strings.Contains(all, tc.want) {
				t.Fatalf("code = %d, tested = %v\n%s", code, tested, all)
			}
			if strings.Contains(all, "s3cret") {
				t.Errorf("the address was printed back:\n%s", all)
			}
			if tc.wantCode == exitOK && !strings.Contains(sent, slack) {
				t.Errorf("request = %s", sent)
			}
		})
	}
}
