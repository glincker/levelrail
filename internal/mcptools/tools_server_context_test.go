package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestServerContextTool(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/server-context" {
			t.Errorf("unexpected request %s %q", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.ServerContext{
			Caller:   apiclient.ServerContextCaller{Kind: "token", Abilities: []string{"read"}},
			Apps:     []apiclient.ServerContextApp{{Name: "shop"}},
			Projects: []apiclient.ServerContextProject{}, Databases: []apiclient.ServerContextDatabase{},
			Domains: []apiclient.ServerContextDomain{}, Servers: []apiclient.ServerContextServer{},
			Problems: []apiclient.ServerContextProblem{}, Freezes: []apiclient.ServerContextFreeze{},
			Incident: []apiclient.ServerContextIncident{},
		})
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_server_context", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var out apiclient.ServerContext
	decodeStructured(t, res, &out)
	if len(out.Apps) != 1 || out.Apps[0].Name != "shop" {
		t.Errorf("output = %+v", out)
	}
}
