package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Each command sends a full replacement, so stored values must survive unpassed flags.
func TestRun_SetKeepsUnpassedFieldsRound3(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		stored string
		want   []string
	}{
		{"pooler", []string{"databases", "pooler", "enable", "main", "--pool-size", "3"},
			`{"pool_size":9,"max_client_conn":50}`, []string{`"pool_size":3`, `"max_client_conn":50`}},
		{"branch deploys", []string{"apps", "branch-deploys", "set", "web", "--mode", "patterns"},
			`{"settings":{"mode":"patterns","patterns":["dev"]}}`, []string{`"patterns":["dev"]`}},
		{"sleep", []string{"apps", "sleep", "enable", "web", "--hold"},
			`{"enabled":true,"idle_minutes":90}`, []string{`"idle_minutes":90`}},
		{"scrape target", []string{"apps", "metrics", "web", "--scraped", "--scrape-port", "9100"},
			`{"configured":true,"port":9000,"path":"/m"}`, []string{`"path":"/m"`}},
		{"restart schedule", []string{"apps", "restart-schedule", "web", "--schedule", "0 3 * * *"},
			`{"schedule":{"schedule":"0 1 * * *","timezone":"Europe/Berlin"}}`, []string{`"timezone":"Europe/Berlin"`}},
		{"office hours", []string{"apps", "office-hours", "web", "--stop", "0 19 * * *", "--start", "0 8 * * *"},
			`{"schedule":{"schedule":"0 1 * * *","timezone":"Europe/Berlin"}}`, []string{`"timezone":"Europe/Berlin"`}},
		{"build runner", []string{"builds", "runner", "web", "--label", "arm"},
			`{"mode":"node","node_id":"n1","pinned":true}`, []string{`"mode":"node"`, `"node_id":"n1"`, `"pinned":true`, `"labels":["arm"]`}},
		{"image signing", []string{"projects", "image-signing", "set", "p1", "--mode", "warn"},
			`{"mode":"enforce","keys":[{"fingerprint":"f","pem":"PEM1"}]}`, []string{`"mode":"warn"`, `"keys":["PEM1"]`}},
		{"rotation", []string{"apps", "secrets", "rotation", "set", "web", "K", "--interval-days", "7"},
			`[{"key":"K","grace_hours":4,"owner":"ops","auto_rotate":true}]`, []string{`"grace_hours":4`, `"owner":"ops"`, `"auto_rotate":true`}},
		{"geo", []string{"domains", "geo", "set", "web", "a.example.com", "--countries", "de"},
			`{"spec":{"mode":"deny","countries":["RU"],"action":"redirect","redirect_url":"https://x","exempt":["203.0.113.7"]}}`, []string{`"mode":"deny"`, `"countries":["DE"]`, `"action":"redirect"`, `"redirect_url":"https://x"`, `"exempt":["203.0.113.7"]`}},
		{"shield", []string{"domains", "shield", "set", "web", "a.example.com", "--burst", "5"},
			`{"spec":{"enabled":true,"rate_per_minute":60,"block_bots":true}}`, []string{`"rate_per_minute":60`, `"block_bots":true`, `"burst":5`}},
		{"branch refresh", []string{"databases", "branch", "refresh", "set", "main", "b1", "--cron", "0 3 * * 1", "--confirm", "b1"},
			`{"schedule":{"cron":"0 1 * * 1","timezone":"Europe/Berlin"}}`, []string{`"timezone":"Europe/Berlin"`}},
		{"maintenance window", []string{"alerts", "maintenance", "update", "w1", "--duration", "3h"},
			`[{"id":"w1","name":"n","cron":"0 2 * * *","duration":"1h","scope":"app","targets":["web"],"enabled":false}]`, []string{`"name":"n"`, `"duration":"3h"`, `"targets":["web"]`, `"enabled":false`}},
		{"cloudflare tunnel", []string{"cloudflare-tunnel", "set"},
			`{"enabled":false,"has_token":true}`, []string{`"enabled":false`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(tc.stored))
					return
				}
				b, _ := io.ReadAll(r.Body)
				sent = string(b)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			runCLIExpectOK(t, append(append([]string{}, tc.args...), "--api-url", srv.URL))
			for _, want := range tc.want {
				if !strings.Contains(sent, want) {
					t.Errorf("body = %s, want %s", sent, want)
				}
			}
		})
	}
}

func TestRun_DashboardURLSetNeedsURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	var out strings.Builder
	if got := run("levelrail-cli-test", []string{"settings", "dashboard-url", "set", "--api-url", srv.URL}, &out, &out, envMap()); got == exitOK {
		t.Errorf("exit = %d, want a validation error", got)
	}
}
