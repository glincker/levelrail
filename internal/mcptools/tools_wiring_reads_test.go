package mcptools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var wiringReadTools = []string{"get_hub", "get_env_contract", "get_deploy_why"}

func TestWiringReadToolsAreReadClass(t *testing.T) {
	for _, n := range wiringReadTools {
		if toolTable[n].Class != ClassRead {
			t.Errorf("%s class %s, want read", n, toolTable[n].Class)
		}
	}
}

func TestWiringReadToolsHiddenWithoutAbility(t *testing.T) {
	got := toolNameSet(listWith(t, connectWith(t, abilityServer(t, []string{"deploy"}, 0), Options{Mode: ModeFull})))
	for _, n := range wiringReadTools {
		if got[n] {
			t.Errorf("%s offered to a token without read", n)
		}
	}
	got = toolNameSet(listWith(t, connectWith(t, abilityServer(t, []string{"read"}, 0), Options{Mode: ModeFull})))
	for _, n := range wiringReadTools {
		if !got[n] {
			t.Errorf("%s missing for a read token", n)
		}
	}
}

func TestGetHubPassesFilters(t *testing.T) {
	var query string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Path + "?" + r.URL.RawQuery
		_, _ = w.Write([]byte(`{"runs":[],"nodes":[],"limit":5,"next_cursor":"c2"}`))
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_hub", Arguments: map[string]any{"app": "web", "kind": "deploy", "limit": 5}})
	if err != nil || res.IsError {
		t.Fatalf("call: %v %s", err, toolResultText(res))
	}
	for _, want := range []string{"/api/v1/hub?", "app=web", "kind=deploy", "limit=5"} {
		if !strings.Contains(query, want) {
			t.Errorf("request %q missing %q", query, want)
		}
	}
}

func TestEnvContractToolsReturnNoValues(t *testing.T) {
	const secretValue = "hunter2-value"
	var checkBody string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/env/contract"):
			_, _ = w.Write([]byte(`{"mode":"warn","rules":[{"key":"DB_URL","required":true,"format":"url","secret":true}]}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/env/contract/check"):
			raw, _ := io.ReadAll(r.Body)
			checkBody = string(raw)
			_, _ = w.Write([]byte(`{"mode":"warn","violations":[{"key":"DB_URL","kind":"missing","reason":"required key is not set"}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_env_contract", map[string]any{"name": "web"}},
		{"get_env_contract", map[string]any{"name": "web", "check": true, "keys": []string{"API_KEY"}}},
	} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %s", c.tool, err, toolResultText(res))
		}
		b, _ := json.Marshal(res.StructuredContent)
		if strings.Contains(string(b), secretValue) || !strings.Contains(string(b), "DB_URL") {
			t.Errorf("%s output %s", c.tool, b)
		}
	}
	if !strings.Contains(checkBody, "API_KEY") || strings.Contains(strings.ToLower(checkBody), "value") {
		t.Errorf("check body should carry key names only: %q", checkBody)
	}
}

func TestGetDeployWhyKeepsEnvAttribution(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/deploys/d1/why" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"deploy_id":"d1","verdict":"crash","new_template_count":0,"new_templates":[],"changes":{"env_changed":["DB_URL"],"env_by":[{"key":"DB_URL","action":"set","actor":"ana","at":"2026-01-01T00:00:00Z"}]},"env_hints":[{"key":"DB_URL","kind":"format","reason":"not a url"}]}`))
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_deploy_why", Arguments: map[string]any{"id": "d1"}})
	if err != nil || res.IsError {
		t.Fatalf("call: %v %s", err, toolResultText(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	for _, want := range []string{"env_by", "env_hints", "not a url"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("output %s missing %q", b, want)
		}
	}
}
