package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestProxyOptions(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		res := apiclient.ProxyOptions{Current: "builtin", Options: []apiclient.ProxyOption{{Kind: "builtin", Title: "Built-in proxy", Recommended: true, Selected: true}}}
		if r.URL.Query().Get("use") != "" {
			res.Switch = &apiclient.ProxySwitch{Use: "nginx", RestartRequired: true, Commands: []apiclient.ProxySwitchCommand{{Run: "lr proxy setup", Why: "dry run"}}}
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()
	run := func(args ...string) string {
		var stdout, stderr bytes.Buffer
		all := append(append([]string{"options"}, args...), "--api-url", srv.URL, "--token", "t")
		if code := runProxy("lr", all, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
			t.Fatalf("code %d: %s", code, stderr.String())
		}
		return stdout.String()
	}
	if out := run(); !strings.Contains(out, "(recommended) [in use]") || query != "" {
		t.Fatalf("list: %q %q", query, out)
	}
	out := run("--use", "nginx", "--app", "web")
	if query != "app=web&use=nginx" || !strings.Contains(out, "needs a restart") || !strings.Contains(out, "lr proxy setup") {
		t.Fatalf("switch: %q %q", query, out)
	}
}
