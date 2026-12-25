package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
)

func TestRun_PluginsRemoveIfUnused(t *testing.T) {
	experimental.Set(experimental.Plugins)
	restoreAllExperimental(t)
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.PluginUses{InUse: true, Channels: []apiclient.PluginUseChannel{{Name: "Ops", Enabled: true}}})
	}))
	defer srv.Close()
	api := []string{"--api-url", srv.URL, "--token", "t"}

	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"plugins", "remove", "example", "--if-unused"}, api...), &stdout, &stderr, envMap())
	if code == exitOK || len(calls) != 1 || !strings.Contains(stderr.String(), `channel "Ops"`) {
		t.Fatalf("if-unused: exit %d, calls %v, stderr %q", code, calls, stderr.String())
	}
	// Without the flag an existing script still removes, after seeing the list.
	runCLIExpectOK(t, append([]string{"plugins", "remove", "example"}, api...))
	if calls[len(calls)-1] != http.MethodDelete {
		t.Errorf("calls = %v", calls)
	}
}
