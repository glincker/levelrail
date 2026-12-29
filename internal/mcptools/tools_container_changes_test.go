package mcptools

import (
	"io"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestContainerChangesTool(t *testing.T) {
	session := newOptionsSession(t, Options{Mode: ModeFull}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/container-changes" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"app":"web","status":"ok","containers":[],"lockdown":{"available":true,"tmpfs":["/tmp"],"volumes":[],"blocked":[]}}`)
	}))
	var out apiclient.AppContainerChanges
	decodeStructured(t, call(t, session, "get_container_changes", map[string]any{"name": "web"}), &out)
	if !out.Lockdown.Available || len(out.Lockdown.Tmpfs) != 1 {
		t.Fatalf("out = %+v", out)
	}
	if res := call(t, session, "get_container_changes", map[string]any{"name": "other"}); !res.IsError {
		t.Fatal("want a tool error for a 403")
	}
	if need := requiredAbilities("get_container_changes", toolTable["get_container_changes"]); len(need) != 1 || need[0] != abilityReadSensitive {
		t.Fatalf("abilities = %v", need)
	}
}
