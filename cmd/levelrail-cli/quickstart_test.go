package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_Quickstart(t *testing.T) {
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"steps":[{"id":"add-app","done":true,"skipped":false,"href":"/apps/new"},{"id":"add-domain","done":false,"skipped":false,"href":"/domains"}],"done":1,"total":2,"next_step":"add-domain","dismissed":false}`))
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"quickstart", "--api-url", srv.URL})
	for _, want := range []string{"add-app", "add-domain", "1 of 2 done, next: add-domain"} {
		if !strings.Contains(out, want) {
			t.Fatalf("checklist %q missing %q", out, want)
		}
	}

	out, _ = runCLIExpectOK(t, []string{"quickstart", "show", "--json", "--api-url", srv.URL})
	var got struct {
		Done int    `json:"done"`
		Next string `json:"next_step"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Done != 1 || got.Next != "add-domain" {
		t.Fatalf("json output %q: %v %+v", out, err, got)
	}
	// The docs generator runs every verb with --help; that must never reach the API.
	runCLIExpectOK(t, []string{"quickstart", "skip", "--help", "--api-url", srv.URL})
	if len(reqs) != 2 || reqs[0] != "GET /api/v1/me/quickstart" {
		t.Fatalf("requests = %v", reqs)
	}
}

func TestPrintMeQuickstartCommands(t *testing.T) {
	var b strings.Builder
	printMeQuickstart(&b, "lr", apiclient.MeQuickstart{Steps: []apiclient.QuickstartStep{
		{ID: "connect_source", Done: true, Href: "/settings/git-connections"},
		{ID: "first_deploy", Href: "/apps/new"},
		{ID: "open_app", Skipped: true, Href: "/apps"},
	}})
	out := b.String()
	if !strings.Contains(out, "lr apps create --name NAME --image IMAGE") {
		t.Errorf("out = %q, want the command for the open step", out)
	}
	if strings.Contains(out, "git-providers add") || strings.Contains(out, "domains add") {
		t.Errorf("out = %q, want no command for done or skipped steps", out)
	}
}
