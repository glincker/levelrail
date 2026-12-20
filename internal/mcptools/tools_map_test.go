package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGetMapListedAndReadOnly(t *testing.T) {
	for _, tool := range listAll(t, Options{Mode: ModeReadOnly}) {
		if tool.Name == "get_map" {
			return
		}
	}
	t.Fatal("get_map missing from the read only listing")
}

func TestGetMapViewsHitReadRoutes(t *testing.T) {
	var paths []string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/groups"):
			_, _ = w.Write([]byte(`{"groups":[{"id":"g1","name":"web","position":0,"members":[{"kind":"app","name":"a"}],"token":"sekret"}]}`))
		case strings.HasSuffix(r.URL.Path, "/topology"):
			_, _ = w.Write([]byte(`{"nodes":[{"id":"app:a","kind":"app","label":"a","env":{"K":"sekret"}}],"edges":[]}`))
		case strings.HasSuffix(r.URL.Path, "/changes"):
			_, _ = w.Write([]byte(`{"app":"a","changes":[],"total":0,"password":"sekret"}`))
		default:
			_, _ = w.Write([]byte(`{"app":"a","entries":[]}`))
		}
	})
	for _, args := range []map[string]any{
		{"view": "topology", "target": "p1"},
		{"view": "groups", "target": "p1"},
		{"view": "health", "target": "a", "window": "7d"},
		{"view": "changes", "target": "a", "window": "6h"},
	} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_map", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%v: err=%v res=%+v", args, err, res)
		}
		b, _ := json.Marshal(res.StructuredContent)
		if strings.Contains(string(b), "sekret") {
			t.Errorf("%v: output leaks a secret looking field", args)
		}
	}
	want := []string{"/api/v1/projects/p1/topology", "/api/v1/projects/p1/groups", "/api/v1/apps/a/incident-timeline", "/api/v1/apps/a/changes"}
	for i, p := range want {
		if i >= len(paths) || paths[i] != p {
			t.Fatalf("paths = %v, want %v", paths, want)
		}
	}
}

func TestGetMapDeniedWithoutAbility(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_map", Arguments: map[string]any{"view": "changes", "target": "a"}})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatal("a 403 from the server must surface as a tool error")
	}
}

func TestGetMapRejectsBadInput(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, args := range []map[string]any{{"view": "nope"}, {"view": "groups"}, {"view": "health"}, {"view": "changes", "target": "a", "window": "x"}, {"view": "changes", "target": "a", "window": "7d"}, {"view": "health", "target": "a", "window": "99999999999d"}, {"view": "groups", "target": ".."}, {"view": "groups", "target": "a?b"}, {"view": "health", "target": "a#b"}, {"view": "health", "target": "a/b"}} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_map", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%v accepted", args)
		}
	}
}
