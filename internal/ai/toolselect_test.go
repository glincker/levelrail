package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/store"
)

func selectSpec(name, desc string) ToolSpec {
	return ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func selectNames(specs []ToolSpec) []string {
	out := make([]string, len(specs))
	for i, s := range specs {
		out[i] = s.Name
	}
	return out
}

func TestSelectTools(t *testing.T) {
	catalog := &fakeToolExecutor{tools: []ToolSpec{
		selectSpec("list_apps", "List apps."),
		selectSpec("list_certificates", "List TLS certificates."),
		selectSpec("drain_node", "Move workloads off a server."),
		selectSpec("get_dashboard", "Read a dashboard."),
	}}
	wrapped := selectingTools{ToolExecutor: catalog, max: 1}
	all, err := wrapped.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	user := func(s string) store.AIChatMessage {
		return store.AIChatMessage{Role: store.AIChatRoleUser, Content: s}
	}
	called := func(name, args string) store.AIChatMessage {
		return store.AIChatMessage{Role: store.AIChatRoleAssistant, ToolCalls: []store.AIChatToolCall{{Name: name, Arguments: json.RawMessage(args)}}}
	}
	tests := []struct {
		name       string
		rows       []store.AIChatMessage
		want, deny []string
	}{
		{"question match", []store.AIChatMessage{user("is my certificate expiring?")}, []string{"list_certificates", "list_apps", findToolsName}, []string{"drain_node", "get_dashboard"}},
		{"find_tools loads more", []store.AIChatMessage{user("hello"), called(findToolsName, `{"query":"drain a server"}`)}, []string{"drain_node"}, []string{"get_dashboard"}},
		{"called tool stays", []store.AIChatMessage{called("get_dashboard", `{}`)}, []string{"get_dashboard"}, []string{"drain_node"}},
		{"exact name", []store.AIChatMessage{user("run drain_node and get_dashboard")}, []string{"drain_node", "get_dashboard"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := selectNames(selectTools(all, tc.rows, 1))
			for _, n := range tc.want {
				if !slices.Contains(got, n) {
					t.Errorf("selected %v, missing %s", got, n)
				}
			}
			for _, n := range tc.deny {
				if slices.Contains(got, n) {
					t.Errorf("selected %v, should not include %s", got, n)
				}
			}
		})
	}

	text, isError, err := wrapped.Call(context.Background(), findToolsName, json.RawMessage(`{"query":"zzzz"}`))
	if err != nil || isError || !strings.Contains(text, "drain_node") {
		t.Errorf("unmatched find_tools = %q, %v, %v, want every name", text, isError, err)
	}
	off, err := selectingTools{ToolExecutor: catalog}.ListTools(context.Background())
	if err != nil || len(off) != len(catalog.tools) {
		t.Errorf("disabled selection listed %v, %v", selectNames(off), err)
	}
}

// Prints the schema bytes sent per step before and after selection.
func TestSelectTools_SchemaBytes(t *testing.T) {
	apiSrv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(apiSrv.Close)
	ctx := context.Background()
	caller, err := NewToolCaller(ctx, apiclient.NewClient(apiSrv.URL, "test-token"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = caller.Close() })

	limit := LimitsFromEnv().ToolSelectMax
	all, err := selectingTools{ToolExecutor: caller, max: limit}.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := selectTools(all, []store.AIChatMessage{{Role: store.AIChatRoleUser, Content: "why did the last deploy of my app fail?"}}, limit)
	size := func(specs []ToolSpec) (n int) {
		for _, s := range specs {
			n += len(s.Name) + len(s.Description) + len(s.InputSchema)
		}
		return n
	}
	t.Logf("tool schema: before %d tools %d bytes, after %d tools %d bytes", len(all)-1, size(all), len(got), size(got))
	if size(got) >= size(all) {
		t.Errorf("selection did not shrink the catalog: %d >= %d", size(got), size(all))
	}
}
