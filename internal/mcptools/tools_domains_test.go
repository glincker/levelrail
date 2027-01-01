package mcptools

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func callDomainWrites(t *testing.T, tool string, args ...map[string]any) []string {
	t.Helper()
	var calls []string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	for _, a := range args {
		a["name"], a["domain"] = "web", "a.example.com"
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: a})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", tool, err, res)
		}
	}
	if m := toolTable[tool]; m.Class != ClassMutate || m.Group != "domains" {
		t.Errorf("%s meta = %+v, want a domains write tool", tool, m)
	}
	if abilityAllows([]string{abilityWrite}, tool, toolTable[tool]) || !abilityAllows([]string{abilityDeploy}, tool, toolTable[tool]) {
		t.Errorf("%s must need deploy, like its API route", tool)
	}
	return calls
}

const domainPath = "/api/v1/apps/web/domains/a.example.com/"

func TestSetDomainMaintenanceTool(t *testing.T) {
	got := callDomainWrites(t, "set_domain_maintenance", map[string]any{"enabled": true}, map[string]any{"enabled": false})
	want := []string{"PUT " + domainPath + "maintenance", "DELETE " + domainPath + "maintenance"}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestSetDomainRedirectTool(t *testing.T) {
	got := callDomainWrites(t, "set_domain_redirect",
		map[string]any{"enabled": true, "target_url": "https://b.example.com"}, map[string]any{"enabled": false})
	want := []string{"PUT " + domainPath + "redirect", "DELETE " + domainPath + "redirect"}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestSetDomainErrorPageTool(t *testing.T) {
	got := callDomainWrites(t, "set_domain_error_page",
		map[string]any{"enabled": true, "status_code": 404, "body": "<p>gone</p>"}, map[string]any{"enabled": false, "status_code": 404})
	want := []string{"PUT " + domainPath + "error-pages", "DELETE " + domainPath + "error-pages?status_code=404"}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestExplainRouteTool(t *testing.T) {
	var got string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"steps":[],"warnings":["forwarder 2 never matches"]}`))
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "explain_route", Arguments: map[string]any{"name": "web", "domain": "a.example.com", "path": "/x"}})
	if err != nil || res.IsError {
		t.Fatalf("explain_route: %v %+v", err, res)
	}
	if want := "POST " + domainPath + "policies/preview"; got != want {
		t.Errorf("call = %q, want %q", got, want)
	}
	if m := toolTable["explain_route"]; m.Class != ClassRead || m.Group != "domains" {
		t.Errorf("meta = %+v, want a domains read tool", m)
	}
}
