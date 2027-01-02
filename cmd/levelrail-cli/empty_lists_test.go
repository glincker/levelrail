package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestEmptyListsNameTheCommandThatFillsThem(t *testing.T) {
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	prev := cliProg
	t.Cleanup(func() { cliProg = prev })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/functions" {
			_, _ = w.Write([]byte(`{"functions":[]}`))
			return
		}
		if r.URL.Path == "/api/v1/compose" {
			_, _ = w.Write([]byte(`{"stacks":[]}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct{ list, verbs string }{
		{"channels list", "channels create"},
		{"backup-targets list", "backup-targets create"},
		{"compose list", "compose deploy"},
		{"sandboxes list", "sandboxes create"},
		{"functions list", "functions deploy"},
		{"storage buckets list", "storage buckets create"},
		{"pipelines list web", "pipelines save"},
		{"pipelines scoped list --instance", "pipelines scoped save"},
	} {
		var stdout, stderr bytes.Buffer
		args := append(strings.Fields(tc.list), "--api-url", srv.URL, "--token", "tok")
		if code := run("levelrail-cli", args, &stdout, &stderr, envMap()); code != exitOK {
			t.Errorf("%s: exit %d, stderr %q", tc.list, code, stderr.String())
			continue
		}
		if want := "run levelrail-cli " + tc.verbs; !strings.Contains(stdout.String(), want) {
			t.Errorf("%s: stdout = %q, want %q", tc.list, stdout.String(), want)
		}
		nodes := clitree.Tree
		for _, w := range strings.Fields(tc.verbs) {
			node, ok := nodes[w]
			if !ok {
				t.Errorf("%s: %q is not in clitree", tc.list, tc.verbs)
				break
			}
			nodes = nil
			if node != nil {
				nodes = node.Subs
			}
		}
	}
}
