package mcptools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/mcptools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The base refuses writes on a read-only connection, so no read-only tool may need one.
func TestReadOnlyToolsStayInsideTheBaseLimit(t *testing.T) {
	routes := loadAPIRoutes(t)
	var mu sync.Mutex
	var calls []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		kept := r.Clone(context.Background())
		kept.Body = io.NopCloser(bytes.NewReader(body))
		mu.Lock()
		calls = append(calls, kept)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	server, _ := mcptools.NewServerWithOptions(apiclient.NewClient(srv.URL, "t"), mcptools.Options{Mode: mcptools.ModeReadOnly})
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	go func() { _ = server.Run(ctx, st) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "readonly-routes", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}
		var args map[string]any
		if raw, err := json.Marshal(tool.InputSchema); err == nil {
			var schema map[string]any
			_ = json.Unmarshal(raw, &schema)
			args = objectArgs(schema)
		}
		mu.Lock()
		calls = nil
		mu.Unlock()
		_, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: args})
		mu.Lock()
		got := append([]*http.Request(nil), calls...)
		mu.Unlock()
		for _, c := range got {
			route, found := matchRoute(routes, c.Method, c.URL.Path)
			if !found {
				if c.Method != http.MethodGet {
					t.Errorf("%s: %s %s is on no known gated route, so a read-only connection refuses it", tool.Name, c.Method, c.URL.Path)
				}
				continue
			}
			// loadAPIRoutes reads ability names as written in source, e.g. AbilityRead.
			ability := map[string]string{
				"AbilityRead": api.AbilityRead, "AbilityReadSensitive": api.AbilityReadSensitive,
				"AbilityWrite": api.AbilityWrite, "AbilityWriteSensitive": api.AbilityWriteSensitive,
				"AbilityDeploy": api.AbilityDeploy, "AbilityRoot": api.AbilityRoot,
			}[route.ability]
			c.Pattern = c.Method + " " + route.pattern
			if !api.ReadOnlyAllows(c, ability) {
				t.Errorf("%s: %s is gated at %s and a read-only connection would refuse it", tool.Name, c.Pattern, route.ability)
			}
		}
	}
}
