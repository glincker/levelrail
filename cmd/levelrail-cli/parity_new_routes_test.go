package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewRouteVerbsCallTheirRoutes(t *testing.T) {
	var gotReq, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotReq, gotBody = r.Method+" "+r.URL.RequestURI(), string(body)
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(p, "/compare"):
			_, _ = io.WriteString(w, `{"production":{"image":"a"},"preview":{"image":"b"},"variables":[{"name":"KEY","preview":"plain"}]}`)
		case strings.HasSuffix(p, "/events"):
			_, _ = io.WriteString(w, `{"state":"ok","events":[{"kind":"reboot"}]}`)
		case r.Method == http.MethodGet && p == "/api/v1/compose":
			_, _ = io.WriteString(w, `{"stacks":[]}`)
		case r.Method == http.MethodGet && (strings.HasSuffix(p, "/guest-links") || strings.HasSuffix(p, "/grants")):
			_, _ = io.WriteString(w, `[]`)
		default:
			_, _ = io.WriteString(w, `{"id":"x","url":"https://example.test/l","seq":7,"hourly":0.5}`)
		}
	}))
	defer srv.Close()

	const preview = "/api/v1/apps/web/previews/3"
	const account = "/api/v1/cloud-accounts/acct"
	cases := []struct {
		args, req, body string
	}{
		{"apps previews compare web 3", "GET " + preview + "/compare", ""},
		{"apps guest-link list web --preview 3", "GET " + preview + "/guest-links", ""},
		{"apps guest-link create web --preview 3 --label sam --expires-in 1h", "POST " + preview + "/guest-links", `"label":"sam"`},
		{"apps guest-link revoke web --preview 3 --id g1", "DELETE " + preview + "/guest-links/g1", ""},
		{"compose ls", "GET /api/v1/compose", ""},
		{"audit-verify --anchor-head", "GET /api/v1/audit-log/anchor", ""},
		{"cloud grants list acct", "GET " + account + "/grants", ""},
		{"cloud grants add acct --principal-id u1 --actions view,share", "POST " + account + "/grants", `"actions":["view","share"]`},
		{"cloud grants update acct g1 --expires-in 2h", "PATCH " + account + "/grants/g1", `"expires_at"`},
		{"cloud grants rm acct g1", "DELETE " + account + "/grants/g1", ""},
		{"cloud instances events acct i1", "GET " + account + "/instances/i1/events", ""},
		{"cloud spend acct --instance-type t3 --region eu", "GET " + account + "/spend/estimate?instance_type=t3&region=eu", ""},
	}
	for _, tc := range cases {
		gotReq, gotBody = "", ""
		var stdout, stderr bytes.Buffer
		args := append(strings.Fields(tc.args), "--api-url", srv.URL)
		if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != exitOK {
			t.Errorf("%s: exit %d, stderr %q", tc.args, code, stderr.String())
			continue
		}
		if gotReq != tc.req || !strings.Contains(gotBody, tc.body) {
			t.Errorf("%s: sent %q %q, want %q containing %q", tc.args, gotReq, gotBody, tc.req, tc.body)
		}
	}
}
