package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

func TestAttentionCommands_ExistInCLI(t *testing.T) {
	params := map[string]string{"app": "web", "scope": "team", "scope_id": "t1", "project": "p1"}
	var feed []apiclient.AttentionFeedItem
	for _, p := range []map[string]string{params, {"project": "p1"}} {
		for _, kind := range attention.Kinds() {
			feed = append(feed, apiclient.AttentionFeedItem{ID: kind + ":x", Kind: kind, Subject: "x", Severity: "warning", Params: p})
		}
	}
	argValues := []string{"web", "team", "t1", "p1", "x"}
	for _, it := range attention.Build(attention.Input{Feed: feed}) {
		if it.Command == "" {
			continue
		}
		words := strings.Fields(it.Command)[1:]
		path, rest, ok := commandPath(words)
		if !ok {
			t.Errorf("%s: %q is not a CLI command", it.Kind, it.Command)
			continue
		}
		var out, errOut bytes.Buffer
		_ = run("levelrail-cli-test", append(slices.Clone(path), "--help"), &out, &errOut, envMap())
		help := out.String() + errOut.String()
		for i, a := range rest {
			// The completion tree omits "attention fix" and "fixes auto", their usage text names them.
			verb := strings.Join(append(slices.Clone(path), rest[:i+1]...), " ")
			switch {
			case strings.HasPrefix(a, "--"):
				if !strings.Contains(help, strings.TrimPrefix(a, "-")) {
					t.Errorf("%s: %q has no flag %s", it.Kind, it.Command, a)
				}
			case slices.Contains(argValues, a) || a == it.ID || a == "updates.announcements":
			case !strings.Contains(help, verb) && !strings.Contains(help, path[len(path)-1]+" "+strings.Join(rest[:i+1], " ")):
				t.Errorf("%s: %q has an unknown verb %q", it.Kind, it.Command, a)
			}
		}
	}
}

func TestAttentionFix_More(t *testing.T) {
	item := func(kind, subject, params string) string {
		return `{"items":[{"id":"` + kind + `:` + subject + `","kind":"` + kind + `","subject":"` + subject + `","severity":"warning","params":{` + params + `}}]}`
	}
	node := func(status, cert string) string {
		return `[{"id":"n1","name":"edge","status":"` + status + `","cert":{"state":"` + cert + `"},"agent":{"outdated":true,"version":"1.0.0","min_version":"2.0.0"}}]`
	}
	maintenance := map[string]string{
		"GET /api/v1/attention/feed":                                item("maintenance_long", "a.example.com", `"app":"web"`),
		"GET /api/v1/apps/web/domains/a.example.com/maintenance":    `{"domain":"a.example.com","enabled":true,"title":"Upgrading"}`,
		"DELETE /api/v1/apps/web/domains/a.example.com/maintenance": `{"domain":"a.example.com","enabled":false}`,
	}
	rebuild := map[string]string{
		"GET /api/v1/attention/feed": item("base_image_rebuild", "base-images", ""),
		"POST /api/v1/apps/bulk":     `{"results":[{"name":"web","status":"would_apply"}],"counts":{"would_apply":1,"ok":1}}`,
	}
	for name, tc := range map[string]struct {
		id     string
		routes map[string]string
		args   []string
		write  string
		writes int
		ok     bool
		want   string
	}{
		"maintenance needs --yes": {"maintenance_long:a.example.com", maintenance, nil, "DELETE ", 0, false, "Upgrading"},
		"maintenance ends":        {"maintenance_long:a.example.com", maintenance, []string{"--yes"}, "DELETE ", 1, true, "maintenance is off"},
		"rebuild needs --yes":     {"base_image_rebuild:base-images", rebuild, nil, "POST ", 1, false, "web"},
		"rebuild previews first":  {"base_image_rebuild:base-images", rebuild, []string{"--yes"}, "POST ", 2, true, "rebuild of 1 app(s)"},
		"renews a connected server": {"node_cert:edge", map[string]string{
			"GET /api/v1/nodes": node("online", "critical"), "POST /api/v1/nodes/n1/cert/renew": `{"requested":true}`,
		}, nil, "POST ", 1, true, "renewal requested"},
		"offline server re-enrolls": {"node_cert:edge", map[string]string{
			"GET /api/v1/nodes": node("offline", "critical"),
		}, []string{"--yes"}, "POST ", 0, true, "nodes reenroll-token n1"},
		"held agent is never forced": {"node_agent:edge", map[string]string{
			"GET /api/v1/nodes": node("online", "ok"), "GET /api/v1/nodes/n1/agent-update": `{"action":"install","held":true}`,
		}, []string{"--yes"}, "POST ", 0, true, "on hold"},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, tc.routes, &seen)
			args := append([]string{"attention", "fix", tc.id, "--api-url", url, "--token", "t"}, tc.args...)
			code, out, errOut := runCLI(args...)
			writes := 0
			for _, s := range seen {
				if strings.HasPrefix(s, tc.write) {
					writes++
				}
			}
			if writes != tc.writes || (code == exitOK) != tc.ok || !strings.Contains(out+errOut, tc.want) {
				t.Fatalf("code %d writes %d out %q err %q seen %v", code, writes, out, errOut, seen)
			}
		})
	}
}
