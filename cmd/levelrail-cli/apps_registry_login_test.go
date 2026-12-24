package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func registryLoginServer(t *testing.T, gitBuilt bool, logins string, calls *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			*calls = append(*calls, r.Method+" "+r.URL.Path+" "+string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/git-source"):
			if !gitBuilt {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"no git source"}`)
				return
			}
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/api/v1/registry-credentials" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, logins)
		case strings.HasSuffix(r.URL.Path, "/registry-credentials"):
			_, _ = io.WriteString(w, `{"name":"ghcr-io","registry_host":"ghcr.io"}`)
		default:
			_, _ = io.WriteString(w, `{"name":"web","image":"ghcr.io/acme/web:1"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAppsRegistryLogin(t *testing.T) {
	const secret = "s3cret-token-value"
	run := func(url string, args ...string) (int, string) {
		var out, errOut bytes.Buffer
		args = append(args, "--api-url", url, "--token", "t")
		code := runAppsRegistryLogin("lr", args, &out, &errOut, func(string) (string, bool) { return "", false }, strings.NewReader(secret+"\n"))
		return code, out.String() + errOut.String()
	}

	var calls []string
	srv := registryLoginServer(t, false, `[]`, &calls)
	code, text := run(srv.URL, "web", "--username", "bot", "--yes")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, text)
	}
	if strings.Contains(text, secret) {
		t.Fatalf("password printed: %s", text)
	}
	if len(calls) != 3 || !strings.Contains(calls[0], secret) || !strings.Contains(calls[1], `"registry_credential":"ghcr-io"`) || !strings.HasPrefix(calls[2], "POST /api/v1/apps/web/deploys") {
		t.Fatalf("calls: %v", calls)
	}

	refusals := []struct {
		name     string
		gitBuilt bool
		logins   string
		args     []string
		want     string
	}{
		{"no consent", false, `[]`, []string{"web", "--username", "bot"}, "--yes"},
		{"git built", true, `[]`, []string{"web", "--username", "bot", "--yes"}, "built from git"},
		{"other host", false, `[{"name":"hub","registry_host":"docker.io"}]`, []string{"web", "--credential", "hub", "--yes"}, "pulls from ghcr.io"},
		{"login exists", false, `[{"name":"gh","registry_host":"ghcr.io"}]`, []string{"web", "--username", "bot", "--yes"}, "--credential gh"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			srv := registryLoginServer(t, tc.gitBuilt, tc.logins, &got)
			code, text := run(srv.URL, tc.args...)
			if code == exitOK || !strings.Contains(text, tc.want) || len(got) != 0 || strings.Contains(text, secret) {
				t.Fatalf("exit %d, writes %v: %s", code, got, text)
			}
		})
	}
}
