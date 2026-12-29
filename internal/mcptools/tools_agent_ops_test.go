package mcptools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

var agentOpsWrites = map[string]struct {
	class   Class
	ability string
}{
	"restore_database_as_new":  {ClassMutate, abilityWriteSensitive},
	"restore_volume_as_new":    {ClassMutate, abilityWriteSensitive},
	"redeploy_preview":         {ClassMutate, abilityDeploy},
	"wake_preview":             {ClassMutate, abilityDeploy},
	"stop_preview":             {ClassMutate, abilityDeploy},
	"teardown_preview":         {ClassDestructive, abilityDeploy},
	"run_held_preview":         {ClassDestructive, abilityWriteSensitive},
	"run_go_live":              {ClassDestructive, abilityRoot},
	"renew_domain_certificate": {ClassDestructive, abilityRoot},
	"add_scheduled_task":       {ClassDestructive, abilityRoot},
	"update_scheduled_task":    {ClassDestructive, abilityRoot},
}

func TestAgentOpsWritesAreGated(t *testing.T) {
	for name, want := range agentOpsWrites {
		m := toolTable[name]
		if m.Class != want.class || !m.WriteGated() {
			t.Errorf("%s: class %s, write gated %v", name, m.Class, m.WriteGated())
		}
		if got := requiredAbilities(name, m); !slices.Contains(got, want.ability) || (want.ability != abilityWriteSensitive && len(got) != 1) {
			t.Errorf("%s: abilities %v, want %s", name, got, want.ability)
		}
	}
	for _, tool := range listAll(t, Options{Mode: ModeFull}) {
		if _, ok := agentOpsWrites[tool.Name]; ok {
			t.Errorf("%s listed without allow-write", tool.Name)
		}
	}
}

func TestAgentOpsNeedConfirmAndDryRunOnlyReads(t *testing.T) {
	var mu sync.Mutex
	var writes, bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			mu.Lock()
			writes, bodies = append(writes, r.URL.Path), append(bodies, string(body))
			mu.Unlock()
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/previews"):
			_ = json.NewEncoder(w).Encode([]apiclient.PreviewEnvironmentResource{{PRNumber: 7, HeadSHA: "abc", IsFork: true}})
		case strings.HasSuffix(r.URL.Path, "/whoami"):
			http.NotFound(w, r)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	session := connectWith(t, apiclient.NewClient(srv.URL, "t"), Options{Mode: ModeFull, AllowWrite: true})
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}

	refused := map[string]map[string]any{
		"stop_preview":       {"name": "web", "pr_number": 7, "confirm": "yes"},
		"run_held_preview":   {"name": "web", "pr_number": 7, "head_sha": "abc", "confirm": ""},
		"run_go_live":        {"name": "web", "domain": "a.example.com", "plan_hash": "h", "confirm": "web"},
		"add_scheduled_task": {"name": "web", "command": []string{"true"}, "schedule": "@daily", "confirm": ""},
	}
	for name, args := range refused {
		if res := call(name, args); !res.IsError {
			t.Errorf("%s ran without a matching confirm", name)
		}
	}
	if res := call("run_held_preview", map[string]any{"name": "web", "pr_number": 7, "head_sha": "", "confirm": "", "dry_run": true}); res.IsError {
		t.Errorf("run_held_preview dry run failed: %+v", res.Content)
	}
	if len(writes) != 0 {
		t.Fatalf("refusals and dry runs wrote: %v", writes)
	}

	if res := call("run_held_preview", map[string]any{"name": "web", "pr_number": 7, "head_sha": "abc", "confirm": "web"}); res.IsError {
		t.Fatalf("run_held_preview: %+v", res.Content)
	}
	if len(bodies) != 1 || strings.Contains(bodies[0], `"share_secrets":true`) {
		t.Errorf("approve must post once and never share secrets: %v", bodies)
	}
}
