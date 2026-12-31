package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefNamesPerCommand(t *testing.T) {
	setTestHome(t, t.TempDir())
	const nodeID, twinA, twinB = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb", "cccccccccccccccccccccccc"
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/nodes"):
			_, _ = w.Write([]byte(`[{"id":"` + nodeID + `","name":"edge"},{"id":"` + twinA + `","name":"twin"},{"id":"` + twinB + `","name":"twin"}]`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/notification-channels"):
			_, _ = w.Write([]byte(`[{"id":"chn_1","name":"ops"},{"id":"chn_2","name":"dev"}]`))
		default:
			body, _ := io.ReadAll(r.Body)
			sent += r.URL.String() + " " + string(body) + "\n"
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"nodes", "retire", "old", "--target", "edge"}, nodeID},
		{[]string{"nodes", "failure-resolve", "old", "app", "web", "--restore", "--target", "edge"}, nodeID},
		{[]string{"nodes", "failure", "--node", "edge"}, nodeID},
		{[]string{"compose", "move", "web", "--node", "edge"}, nodeID},
		{[]string{"nodes", "apply-settings", "src", "--to", "edge," + twinA}, nodeID},
		{[]string{"nodes", "certs", "renew", "--node", "edge"}, nodeID},
		{[]string{"upgrade", "auto", "set", "--notify", "ops,dev"}, `"chn_1","chn_2"`},
	} {
		sent = ""
		var out, errb bytes.Buffer
		run("levelrail-cli-test", append(tc.args, "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
		if !strings.Contains(sent, tc.want) {
			t.Errorf("%v sent %q, want %q\n%s", tc.args, sent, tc.want, errb.String())
		}
	}

	for _, args := range [][]string{
		{"nodes", "failure", "--node", "twin"},
		{"nodes", "certs", "renew", "--node", "edge,twin"},
	} {
		sent = ""
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
		if code == exitOK || sent != "" || !strings.Contains(errb.String(), "matches 2 nodes") {
			t.Errorf("%v: code = %d, sent = %q\n%s", args, code, sent, errb.String())
		}
	}
}
