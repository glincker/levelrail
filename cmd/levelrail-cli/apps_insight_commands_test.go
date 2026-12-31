package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type stubReply struct {
	status int
	body   string
}

// routeStub answers "METHOD path" keys with canned replies and records every request.
func routeStub(t *testing.T, routes map[string]stubReply) (url string, seen func() []string) {
	t.Helper()
	var mu sync.Mutex
	var log []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		log = append(log, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		reply, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			reply = stubReply{http.StatusNotFound, `{"error":"no such thing"}`}
		}
		w.Header().Set("Content-Type", "application/json")
		if reply.status != 0 {
			w.WriteHeader(reply.status)
		}
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), log...)
	}
}

type cliReadCase struct {
	name string
	args []string
	path string
	body string
	want []string
}

// checkReadCommand covers table output, --json and a server error for one read command.
func checkReadCommand(t *testing.T, c cliReadCase) {
	t.Helper()
	url, _ := routeStub(t, map[string]stubReply{"GET " + c.path: {body: c.body}})
	code, out, errOut := runCLI(append(c.args, "--api-url", url)...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range c.want {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	code, out, errOut = runCLI(append(c.args, "--api-url", url, "--json")...)
	if code != exitOK || !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("--json exit %d out %q stderr %q", code, out, errOut)
	}
	bad, _ := routeStub(t, map[string]stubReply{"GET " + c.path: {http.StatusInternalServerError, `{"error":"boom"}`}})
	if code, _, _ = runCLI(append(c.args, "--api-url", bad)...); code == exitOK {
		t.Error("server error exited 0")
	}
}

func TestAppInsightCommands(t *testing.T) {
	for _, c := range []cliReadCase{
		{"image-history", []string{"apps", "image-history", "web"}, "/api/v1/apps/web/image-history",
			`{"warn_percent":20,"points":[{"deploy_id":"dep_1","bytes":2097152,"delta_bytes":1048576,"grew":true}]}`,
			[]string{"dep_1", "2.0 MB", "+1.0 MB", "grew 20% or more"}},
		{"deploy-search", []string{"apps", "deploy-search", "web", "--match", "oom"}, "/api/v1/apps/web/deploy-log-search",
			`{"searched":3,"matches":[{"deploy_id":"dep_2","line":7,"text":"oom killed"}],"truncated":true}`,
			[]string{"dep_2", "line 7: oom killed", "results cut short"}},
		{"quiet", []string{"apps", "quiet"}, "/api/v1/apps-quiet",
			`{"days":30,"apps":[{"name":"old","status":"running","reason":"no_domain"}]}`,
			[]string{"old", "never deployed", "no domain"}},
	} {
		t.Run(c.name, func(t *testing.T) { checkReadCommand(t, c) })
	}
}

func TestAppInsightCommandsRejectBadArgs(t *testing.T) {
	url, seen := routeStub(t, nil)
	for _, args := range [][]string{
		{"apps", "image-history"},
		{"apps", "deploy-search"},
		{"apps", "quiet", "--days", "soon"},
	} {
		if code, _, _ := runCLI(append(args, "--api-url", url)...); code == exitOK {
			t.Errorf("%v exited 0", args)
		}
	}
	if got := seen(); len(got) != 0 {
		t.Errorf("bad args reached the server: %v", got)
	}
}
