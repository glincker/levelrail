package mcptools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newTestSession starts a fake control-plane API server driven by
// apiHandler, wires a real *apiclient.Client to it, registers every tool
// against that client on a fresh *mcp.Server, and connects an in-process
// MCP client to it over mcp.NewInMemoryTransports: the SDK's own
// in-process test harness, so this exercises the real tool-call wire
// path (schema validation, JSON marshaling, error mapping) without a
// subprocess or real stdio.
func newTestSession(t *testing.T, apiHandler http.HandlerFunc) *mcp.ClientSession {
	t.Helper()
	return newTestSessionWithOptions(t, Options{Mode: ModeFull}, apiHandler)
}

func newTestSessionWithOptions(t *testing.T, opts Options, apiHandler http.HandlerFunc) *mcp.ClientSession {
	t.Helper()

	// The ability probe is answered 404 (fail open) so handlers only see the tool's own requests.
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The confirm probe likewise gets 404, a server without the setting.
		if r.URL.Path == "/api/v1/auth/my-access" || r.URL.Path == "/api/v1/auth/whoami" {
			http.NotFound(w, r)
			return
		}
		apiHandler(w, r)
	}))
	t.Cleanup(apiSrv.Close)

	client := apiclient.NewClient(apiSrv.URL, "test-token")
	server, _ := NewServerWithOptions(client, opts)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	ctx := context.Background()
	go func() { _ = server.Run(ctx, serverTransport) }()

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	session, err := mcpClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// decodeStructured unmarshals a successful CallToolResult's
// StructuredContent into out, failing the test on any error or on an
// unexpected IsError result.
func decodeStructured(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool call returned an error result: %s", toolResultText(result))
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal StructuredContent: %v", err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("unmarshal StructuredContent into %T: %v", out, err)
	}
}

func toolResultText(result *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func TestListApps(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/apps" {
			t.Errorf("request = %s %s, want GET /api/v1/apps", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		if got := r.URL.Query().Get("limit"); got != "50" {
			t.Errorf("limit = %q, want the default page of 50", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "120")
		_ = json.NewEncoder(w).Encode([]apiclient.AppResource{{Name: "web", Image: "nginx:1", Port: 80}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_apps", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(list_apps) error = %v", err)
	}
	var page listAppsOutput
	decodeStructured(t, result, &page)
	if len(page.Apps) != 1 || page.Apps[0].Name != "web" || page.Total != 120 || page.NextOffset != 1 {
		t.Errorf("page = %+v, want app web, total 120, next_offset 1", page)
	}
}

func TestGetApp(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web" {
			t.Errorf("path = %q, want /api/v1/apps/web", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppResource{
			Name: "web", Image: "nginx:1", Port: 80,
			Command:    []string{"nginx", "-g", "daemon off;"},
			BindMounts: []apiclient.AppBindMountResource{{HostPath: "/srv/web/uploads", ContainerPath: "/uploads", ReadOnly: true}},
		})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_app", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(get_app) error = %v", err)
	}
	var app apiclient.AppResource
	decodeStructured(t, result, &app)
	if app.Name != "web" {
		t.Errorf("app.Name = %q, want %q", app.Name, "web")
	}
	if len(app.Command) != 3 || app.Command[0] != "nginx" {
		t.Errorf("app.Command = %v, want [nginx -g daemon off;]", app.Command)
	}
	if len(app.BindMounts) != 1 || app.BindMounts[0].HostPath != "/srv/web/uploads" || !app.BindMounts[0].ReadOnly {
		t.Errorf("app.BindMounts = %+v, want one read-only bind mount at /srv/web/uploads", app.BindMounts)
	}
}

func TestDeployApp(t *testing.T) {
	var gotBody map[string]string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/dashboard-url" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/deploys" {
			t.Errorf("request = %s %s, want POST /api/v1/apps/web/deploys", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "nginx:2", Port: 80})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "deploy_app",
		Arguments: map[string]any{"name": "web", "image": "nginx:2"},
	})
	if err != nil {
		t.Fatalf("CallTool(deploy_app) error = %v", err)
	}
	var app apiclient.AppResource
	decodeStructured(t, result, &app)
	if app.Image != "nginx:2" {
		t.Errorf("app.Image = %q, want %q", app.Image, "nginx:2")
	}
	if gotBody["image"] != "nginx:2" {
		t.Errorf("request body image = %q, want %q", gotBody["image"], "nginx:2")
	}
}

func TestDeployCompose(t *testing.T) {
	var gotContentType string
	var gotBody []byte
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/myapp/compose" {
			t.Errorf("path = %q, want /api/v1/apps/myapp/compose", r.URL.Path)
		}
		gotContentType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.ComposeDeployResult{
			AppID:    "myapp",
			Services: []apiclient.AppResource{{Name: "web", Image: "nginx:latest", Port: 80}},
		})
	})

	compose := "services:\n  web:\n    image: nginx:latest\n"
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "deploy_compose",
		Arguments: map[string]any{"name": "myapp", "compose": compose},
	})
	if err != nil {
		t.Fatalf("CallTool(deploy_compose) error = %v", err)
	}
	var out apiclient.ComposeDeployResult
	decodeStructured(t, result, &out)
	if out.AppID != "myapp" || len(out.Services) != 1 {
		t.Errorf("ComposeDeployResult = %+v, want AppID=myapp with one service", out)
	}
	if gotContentType != "text/yaml" {
		t.Errorf("Content-Type = %q, want text/yaml", gotContentType)
	}
	if string(gotBody) != compose {
		t.Errorf("request body = %q, want raw compose YAML %q", gotBody, compose)
	}
}

func TestRestartApp(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/restart" {
			t.Errorf("request = %s %s, want POST /api/v1/apps/web/restart", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "nginx:1", Port: 80})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "restart_app", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(restart_app) error = %v", err)
	}
	var app apiclient.AppResource
	decodeStructured(t, result, &app)
	if app.Name != "web" {
		t.Errorf("app.Name = %q, want %q", app.Name, "web")
	}
}

func TestGetAppStatus(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/apps/web/deploys":
			_ = json.NewEncoder(w).Encode([]apiclient.ConditionResource{{Type: "Ready", Status: "True", Reason: "Reconciled"}})
		case "/api/v1/apps/web/processes":
			_ = json.NewEncoder(w).Encode(apiclient.AppProcesses{
				Processes: []apiclient.AppProcess{{Name: "web", Replicas: 1}, {Name: "jobs", Command: []string{"run", "--key=hidden-value"}}},
				Release:   &apiclient.AppRelease{Status: "failed", Output: "hidden-value"},
			})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_app_status", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(get_app_status) error = %v", err)
	}
	var out appStatusOutput
	decodeStructured(t, result, &out)
	if len(out.Conditions) != 1 || out.Conditions[0].Type != "Ready" {
		t.Errorf("conditions = %+v, want one Ready condition", out.Conditions)
	}
	if len(out.Processes) != 2 || out.Processes[1].Replicas != 0 || out.ReleaseStatus != "failed" {
		t.Errorf("status = %+v, want a stopped worker and a failed release", out)
	}
	if raw, _ := json.Marshal(result); strings.Contains(string(raw), "hidden-value") {
		t.Errorf("result leaks release output or command: %s", raw)
	}
}

func TestListDeploys(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/deploys" {
			t.Errorf("path = %q, want /api/v1/apps/web/deploys", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.ConditionResource{{Type: "Ready", Status: "True"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_deploys", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(list_deploys) error = %v", err)
	}
	var conditions []apiclient.ConditionResource
	decodeStructured(t, result, &conditions)
	if len(conditions) != 1 {
		t.Errorf("conditions = %+v, want one entry", conditions)
	}
}

func TestDiagnoseAppFailure(t *testing.T) {
	var gotPath, gotQuery string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("deploy_id")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.DiagnosisResource{
			Explanation:     "The container could not bind to its configured port.",
			Suggestion:      "Free up the port or change app.yaml.",
			Confidence:      "high",
			MatchedSignals:  []apiclient.DiagnosisSignal{{Source: "deploy_attempt.error", Excerpt: "port is already allocated"}},
			DeployAttemptID: "dep_1",
		})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "diagnose_app_failure",
		Arguments: map[string]any{"name": "web", "deploy_id": "dep_1"},
	})
	if err != nil {
		t.Fatalf("CallTool(diagnose_app_failure) error = %v", err)
	}
	if gotPath != "/api/v1/apps/web/diagnose" {
		t.Errorf("path = %q, want /api/v1/apps/web/diagnose", gotPath)
	}
	if gotQuery != "dep_1" {
		t.Errorf("deploy_id query = %q, want %q", gotQuery, "dep_1")
	}
	var diagnosis apiclient.DiagnosisResource
	decodeStructured(t, result, &diagnosis)
	if diagnosis.Confidence != "high" || len(diagnosis.MatchedSignals) != 1 {
		t.Errorf("diagnosis = %+v, want confidence=high with one matched signal", diagnosis)
	}
}

func TestGetAppLogs(t *testing.T) {
	var gotQuery string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/logs" {
			t.Errorf("path = %q, want /api/v1/apps/web/logs", r.URL.Path)
		}
		gotQuery = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		entries := make([]apiclient.LogEntryResource, 0, 250)
		for i := 0; i < 250; i++ {
			entries = append(entries, apiclient.LogEntryResource{Message: "line"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"entries": entries})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_app_logs",
		Arguments: map[string]any{"name": "web", "query": "panic"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_app_logs) error = %v", err)
	}
	var entries []apiclient.LogEntryResource
	decodeStructured(t, result, &entries)
	if len(entries) != maxLogTail {
		t.Errorf("len(entries) = %d, want the hard cap %d even though the server returned more", len(entries), maxLogTail)
	}
	if gotQuery != "panic" {
		t.Errorf("q query param = %q, want %q", gotQuery, "panic")
	}
}

func TestGetAppLogs_InvalidSince(t *testing.T) {
	session := newTestSession(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("API server should not be called for an invalid --since")
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_app_logs",
		Arguments: map[string]any{"name": "web", "since": "not-a-duration"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_app_logs) transport error = %v", err)
	}
	if !result.IsError {
		t.Fatalf("IsError = false, want true for an invalid since value")
	}
	if !strings.Contains(toolResultText(result), "invalid since") {
		t.Errorf("error text = %q, want it to mention the invalid since value", toolResultText(result))
	}
}

func TestListDatabases(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/databases" {
			t.Errorf("path = %q, want /api/v1/databases", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.DatabaseResource{{Name: "main", Engine: "postgres", Version: "16"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_databases", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(list_databases) error = %v", err)
	}
	var databases []apiclient.DatabaseResource
	decodeStructured(t, result, &databases)
	if len(databases) != 1 || databases[0].Engine != "postgres" {
		t.Errorf("databases = %+v, want one postgres database", databases)
	}
}

func TestGetDatabase(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/databases/main" {
			t.Errorf("path = %q, want /api/v1/databases/main", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.DatabaseResource{Name: "main", Engine: "postgres", Version: "16"})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_database", Arguments: map[string]any{"name": "main"}})
	if err != nil {
		t.Fatalf("CallTool(get_database) error = %v", err)
	}
	var database apiclient.DatabaseResource
	decodeStructured(t, result, &database)
	if database.Name != "main" {
		t.Errorf("database.Name = %q, want %q", database.Name, "main")
	}
}

func TestListServiceTemplates(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/service-templates" {
			t.Errorf("path = %q, want /api/v1/service-templates", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.ServiceTemplateListItem{{ID: "redis", Name: "Redis", Category: "database"}, {ID: "ghost", Name: "Ghost", Category: "cms"}, {ID: "postgres", Name: "Postgres", Category: "database"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_service_templates", Arguments: map[string]any{"category": "Database", "limit": 1, "offset": 1}})
	if err != nil {
		t.Fatalf("CallTool(list_service_templates) error = %v", err)
	}
	var out listTemplatesOutput
	decodeStructured(t, result, &out)
	if len(out.Templates) != 1 || out.Templates[0].ID != "postgres" || out.Total != 2 || out.NextOffset != 0 {
		t.Errorf("out = %+v, want the second database entry of 2", out)
	}
	if got := pageTemplates([]apiclient.ServiceTemplateListItem{{ID: "a", Tags: []string{"blog"}}, {ID: "b"}}, listTemplatesInput{Query: "BLOG"}); got.Total != 1 {
		t.Errorf("query total = %d, want 1", got.Total)
	}
}

func TestGetServiceTemplate(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/service-templates/postgres" {
			t.Errorf("path = %q, want /api/v1/service-templates/postgres", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.ServiceTemplateDetail{ID: "postgres", Name: "Postgres", Compose: "services:\n  postgres:\n    image: postgres:16\n"})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_service_template", Arguments: map[string]any{"id": "postgres"}})
	if err != nil {
		t.Fatalf("CallTool(get_service_template) error = %v", err)
	}
	var template apiclient.ServiceTemplateDetail
	decodeStructured(t, result, &template)
	if template.Compose == "" {
		t.Errorf("template.Compose is empty, want the full compose body")
	}
}

// TestToolError_SurfacesAPIMessage is the "403 should clearly say the
// token lacks the required ability" contract: a REST-level error must
// come back as a real MCP tool error whose text is the control plane's
// own message, not a generic "request failed".
func TestToolError_SurfacesAPIMessage(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"token lacks the required ability"}`))
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_apps", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(list_apps) transport error = %v", err)
	}
	if !result.IsError {
		t.Fatalf("IsError = false, want true for a 403 response")
	}
	text := toolResultText(result)
	if !strings.Contains(text, "token lacks the required ability") {
		t.Errorf("error text = %q, want it to contain the server's own 403 message", text)
	}
	if !strings.Contains(text, "403") {
		t.Errorf("error text = %q, want it to contain the status code 403", text)
	}
}

func TestRollbackApp(t *testing.T) {
	var gotBody map[string]string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/deploys" {
			t.Errorf("request = %s %s, want POST /api/v1/apps/web/deploys", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "nginx:1", Port: 80})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "rollback_app",
		Arguments: map[string]any{"name": "web", "image": "nginx:1"},
	})
	if err != nil {
		t.Fatalf("CallTool(rollback_app) error = %v", err)
	}
	var app apiclient.AppResource
	decodeStructured(t, result, &app)
	if app.Image != "nginx:1" {
		t.Errorf("app.Image = %q, want %q", app.Image, "nginx:1")
	}
	if gotBody["image"] != "nginx:1" {
		t.Errorf("request body image = %q, want %q", gotBody["image"], "nginx:1")
	}
}

func TestRollbackAppToDeploy(t *testing.T) {
	var gotBody map[string]any
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/deploys/dep_1/rollback" {
			t.Errorf("request = %s %s, want POST /api/v1/apps/web/deploys/dep_1/rollback", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "nginx:1@sha256:abc", Port: 80})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "rollback_app_to_deploy",
		Arguments: map[string]any{"name": "web", "deploy_id": "dep_1", "override_freeze": true, "override_reason": "known-good rollback"},
	})
	if err != nil {
		t.Fatalf("CallTool(rollback_app_to_deploy) error = %v", err)
	}
	var app apiclient.AppResource
	decodeStructured(t, result, &app)
	if app.Image != "nginx:1@sha256:abc" {
		t.Errorf("app.Image = %q, want %q", app.Image, "nginx:1@sha256:abc")
	}
	if gotBody["override_freeze"] != true || gotBody["override_reason"] != "known-good rollback" {
		t.Errorf("request body = %+v, want override_freeze=true and override_reason set", gotBody)
	}
}

func TestListNodes(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/nodes" {
			t.Errorf("request = %s %s, want GET /api/v1/nodes", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.NodeResource{{ID: "n1", Name: "node-1", Status: "ready"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_nodes", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(list_nodes) error = %v", err)
	}
	var nodes []apiclient.NodeResource
	decodeStructured(t, result, &nodes)
	if len(nodes) != 1 || nodes[0].ID != "n1" {
		t.Errorf("nodes = %+v, want one node with id n1", nodes)
	}
}

func TestGetNode(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/nodes/n1" {
			t.Errorf("path = %q, want /api/v1/nodes/n1", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.NodeResource{ID: "n1", Name: "node-1", Status: "ready"})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_node", Arguments: map[string]any{"id": "n1"}})
	if err != nil {
		t.Fatalf("CallTool(get_node) error = %v", err)
	}
	var node apiclient.NodeResource
	decodeStructured(t, result, &node)
	if node.ID != "n1" {
		t.Errorf("node.ID = %q, want %q", node.ID, "n1")
	}
}

func TestGetNodeHealth(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/nodes/n1/health" {
			t.Errorf("path = %q, want /api/v1/nodes/n1/health", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.ConditionResource{{Type: "Ready", Status: "True"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_node_health", Arguments: map[string]any{"id": "n1"}})
	if err != nil {
		t.Fatalf("CallTool(get_node_health) error = %v", err)
	}
	var conditions []apiclient.ConditionResource
	decodeStructured(t, result, &conditions)
	if len(conditions) != 1 || conditions[0].Type != "Ready" {
		t.Errorf("conditions = %+v, want one Ready condition", conditions)
	}
}

func TestListPreviewEnvironments(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/previews" {
			t.Errorf("path = %q, want /api/v1/apps/web/previews", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.PreviewEnvironmentResource{{PRNumber: 42, Branch: "feature-x", Status: "ready"}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_preview_environments", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(list_preview_environments) error = %v", err)
	}
	var previews []apiclient.PreviewEnvironmentResource
	decodeStructured(t, result, &previews)
	if len(previews) != 1 || previews[0].PRNumber != 42 {
		t.Errorf("previews = %+v, want one preview for PR 42", previews)
	}
}

func TestListAlertRules(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/alerts" {
			t.Errorf("path = %q, want /api/v1/apps/web/alerts", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.AlertRuleResource{{ID: "r1", Name: "high-cpu", Kind: "threshold", Enabled: true}})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_alert_rules", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatalf("CallTool(list_alert_rules) error = %v", err)
	}
	var rules []apiclient.AlertRuleResource
	decodeStructured(t, result, &rules)
	if len(rules) != 1 || rules[0].ID != "r1" {
		t.Errorf("rules = %+v, want one rule with id r1", rules)
	}
}

func TestGetAppMetrics(t *testing.T) {
	var gotQuery url.Values
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/metrics" {
			t.Errorf("path = %q, want /api/v1/apps/web/metrics", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppMetricsResource{
			Metric: "cpu_percent",
			Points: []apiclient.MetricPointResource{{Value: 12.5, Count: 4}},
		})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_app_metrics",
		Arguments: map[string]any{"name": "web", "metric": "cpu_percent", "since": "30m", "step": "60s"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_app_metrics) error = %v", err)
	}
	var metrics apiclient.AppMetricsResource
	decodeStructured(t, result, &metrics)
	if metrics.Metric != "cpu_percent" || len(metrics.Points) != 1 {
		t.Errorf("metrics = %+v, want one cpu_percent point", metrics)
	}
	if gotQuery.Get("metric") != "cpu_percent" {
		t.Errorf("metric query param = %q, want %q", gotQuery.Get("metric"), "cpu_percent")
	}
	if gotQuery.Get("step") != "1m0s" {
		t.Errorf("step query param = %q, want %q", gotQuery.Get("step"), "1m0s")
	}
}

func TestGetAppMetrics_InvalidSince(t *testing.T) {
	session := newTestSession(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("API server should not be called for an invalid since")
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_app_metrics",
		Arguments: map[string]any{"name": "web", "metric": "cpu_percent", "since": "not-a-duration"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_app_metrics) transport error = %v", err)
	}
	if !result.IsError {
		t.Fatalf("IsError = false, want true for an invalid since value")
	}
	if !strings.Contains(toolResultText(result), "invalid since") {
		t.Errorf("error text = %q, want it to mention the invalid since value", toolResultText(result))
	}
}

func TestGetAppMetrics_InvalidStep(t *testing.T) {
	session := newTestSession(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("API server should not be called for an invalid step")
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_app_metrics",
		Arguments: map[string]any{"name": "web", "metric": "cpu_percent", "step": "not-a-duration"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_app_metrics) transport error = %v", err)
	}
	if !result.IsError {
		t.Fatalf("IsError = false, want true for an invalid step value")
	}
	if !strings.Contains(toolResultText(result), "invalid step") {
		t.Errorf("error text = %q, want it to mention the invalid step value", toolResultText(result))
	}
}

func TestPruneSystem(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/system/prune" {
			t.Errorf("request = %s %s, want POST /api/v1/system/prune", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.SystemPruneResult{
			ContainersRemoved:        []string{"old-web-1"},
			ContainersReclaimedBytes: 1024,
			ImagesRemoved:            []string{"nginx:old"},
			ImagesReclaimedBytes:     2048,
		})
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "prune_system", Arguments: map[string]any{"confirm": true}})
	if err != nil {
		t.Fatalf("CallTool(prune_system) error = %v", err)
	}
	var out apiclient.SystemPruneResult
	decodeStructured(t, result, &out)
	if len(out.ContainersRemoved) != 1 || out.ImagesReclaimedBytes != 2048 {
		t.Errorf("out = %+v, want one removed container and 2048 image bytes reclaimed", out)
	}
}

func TestPruneSystemNeedsConfirm(t *testing.T) {
	session := newTestSession(t, func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "prune_system", Arguments: map[string]any{"confirm": false}})
	if err != nil {
		t.Fatalf("CallTool(prune_system) error = %v", err)
	}
	if !result.IsError || !strings.Contains(toolResultText(result), "confirm=true") {
		t.Errorf("result = %q, want a refusal", toolResultText(result))
	}
}

// toolCase is one tool name plus the arguments to call it with, the
// shared shape every *_Surface403 test in this package tables its tools
// as.
type toolCase struct {
	tool string
	args map[string]any
}

// assertToolsSurface403 proves each of cases' tools surfaces a 403
// ability-check failure as a real MCP tool error carrying the server's
// own message: the same contract TestToolError_SurfacesAPIMessage
// checks for list_apps, extracted here since every *_Surface403 test in
// this package (one per feature area, so each tool's own regression is
// independently visible) repeated this exact loop body.
func assertToolsSurface403(t *testing.T, cases []toolCase) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.tool, func(t *testing.T) {
			session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"token lacks the required ability"}`))
			})

			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
			if err != nil {
				t.Fatalf("CallTool(%s) transport error = %v", tt.tool, err)
			}
			if !result.IsError {
				t.Fatalf("IsError = false, want true for a 403 response")
			}
			text := toolResultText(result)
			if !strings.Contains(text, "token lacks the required ability") {
				t.Errorf("error text = %q, want it to contain the server's own 403 message", text)
			}
			if !strings.Contains(text, "403") {
				t.Errorf("error text = %q, want it to contain the status code 403", text)
			}
		})
	}
}

// TestNewTools_Surface403 is the same "ability-check 403 surfaces as a
// real MCP tool error with the server's own message" contract
// TestToolError_SurfacesAPIMessage already covers for list_apps, checked
// individually for every tool added alongside rollback/nodes/previews/
// alerts/metrics, since each hits its own distinct API path and any of
// them could regress independently of the others.
func TestNewTools_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{
		{"rollback_app", map[string]any{"name": "web", "image": "nginx:1"}},
		{"rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "dep_1"}},
		{"list_nodes", map[string]any{}},
		{"get_node", map[string]any{"id": "n1"}},
		{"get_node_health", map[string]any{"id": "n1"}},
		{"list_preview_environments", map[string]any{"name": "web"}},
		{"list_alert_rules", map[string]any{"name": "web"}},
		{"get_app_metrics", map[string]any{"name": "web", "metric": "cpu_percent"}},
		{"diagnose_app_failure", map[string]any{"name": "web"}},
		{"list_feature_flags", map[string]any{"name": "web"}},
		{"get_feature_flag", map[string]any{"name": "web", "id": "f1"}},
		{"get_system_doctor", map[string]any{}},
		{"get_onboarding_status", map[string]any{}},
		{"list_webhook_deliveries", map[string]any{"name": "web"}},
		{"list_backup_verifications", map[string]any{"name": "main", "backup_id": "bkp1"}},
		{"get_latest_backup_verification", map[string]any{"name": "main", "backup_id": "bkp1"}},
		{"compare_deploys", map[string]any{"name": "web", "from": "dep_1"}},
		{"get_deploy_timeline", map[string]any{"deploy_id": "dep_1"}},
		{"get_deploy_receipt", map[string]any{"name": "web", "deploy_id": "dep_1"}},
		{"list_notification_deliveries", map[string]any{"id": "c1"}},
		{"list_audit_log", map[string]any{}},
		{"prune_system", map[string]any{"confirm": true}},
	})
}

func TestToolError_NotFound(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"app not found"}`))
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_app", Arguments: map[string]any{"name": "ghost"}})
	if err != nil {
		t.Fatalf("CallTool(get_app) transport error = %v", err)
	}
	if !result.IsError {
		t.Fatalf("IsError = false, want true for a 404 response")
	}
	if !strings.Contains(toolResultText(result), "app not found") {
		t.Errorf("error text = %q, want it to contain the server's own 404 message", toolResultText(result))
	}
}
