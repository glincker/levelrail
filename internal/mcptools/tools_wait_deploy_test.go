package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func waitTestSession(t *testing.T, outcomes []string) (*mcp.ClientSession, *[]string) {
	t.Helper()
	t.Setenv(EnvWaitInterval, "1")
	var mu sync.Mutex
	var paths []string
	calls := 0
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		i := min(calls, len(outcomes)-1)
		calls++
		d := apiclient.DeployAttemptResource{ID: "dep_9", ServiceName: "web", Status: "running", Outcome: outcomes[i]}
		if outcomes[i] == "failed" {
			d.Status = "failed"
			d.Failure = &apiclient.DeployFailure{Code: "missing_env", DeployID: "dep_9", App: "web"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(d)
	})
	return session, &paths
}

func TestWaitForDeployPollsUntilFailure(t *testing.T) {
	session, paths := waitTestSession(t, []string{"in_progress", "failed"})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_deploy", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatal(err)
	}
	var got waitForDeployOutput
	decodeStructured(t, result, &got)
	if got.Status != "failed" || got.PollAgain || got.Failure == nil || got.Failure.Code != "missing_env" || got.DeployID != "dep_9" {
		t.Fatalf("got %+v", got)
	}
	if len(*paths) < 2 || (*paths)[0] != "/api/v1/apps/web/deploys/latest" || (*paths)[1] != "/api/v1/apps/web/deploys/dep_9" {
		t.Errorf("latest was not pinned to the concrete id: %v", *paths)
	}
}

func TestWaitForDeployWindowReturnsPollAgain(t *testing.T) {
	session, _ := waitTestSession(t, []string{"in_progress"})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_deploy", Arguments: map[string]any{"name": "web", "max_wait_seconds": 1}})
	if err != nil {
		t.Fatal(err)
	}
	var got waitForDeployOutput
	decodeStructured(t, result, &got)
	if got.Status != "in_progress" || !got.PollAgain || got.DeployID != "dep_9" {
		t.Fatalf("got %+v", got)
	}
}

func TestWaitForDeployFailureCarriesCleanDiagnosis(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/apps/web/diagnose" {
			_, _ = w.Write([]byte(`{"confidence":"high","causes":[{"code":"WRONG_PORT","explanation":"listens on 3000","fixes":[{"label":"set port 3000"}]}]}`))
			return
		}
		d := apiclient.DeployAttemptResource{ID: "dep_9", ServiceName: "web", Status: "failed", Outcome: "failed"}
		d.Failure = &apiclient.DeployFailure{
			Code: "port_mismatch", Cause: "no listener", SuggestedFix: "expose the port",
			LogExcerpt: "\x1b[31mboom\x1b[0m password=hunter2secret token=abcdef0123456789abcdef0123456789",
		}
		_ = json.NewEncoder(w).Encode(d)
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_deploy", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatal(err)
	}
	var got waitForDeployOutput
	decodeStructured(t, result, &got)
	if got.Diagnosis == nil || got.Diagnosis.Class != "port_mismatch" || got.Diagnosis.Confidence != "high" || got.Diagnosis.Fix != "expose the port" {
		t.Fatalf("diagnosis %+v", got.Diagnosis)
	}
	ex := got.Diagnosis.Excerpt
	if strings.Contains(ex, "\x1b") || strings.Contains(ex, "hunter2secret") || strings.Contains(ex, "abcdef0123456789abcdef0123456789") {
		t.Errorf("excerpt not clean: %q", ex)
	}
}

func TestDeployAppWaitReturnsDiagnosisOnFailure(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	var posted bool
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps/web/deploys":
			posted = true
			_, _ = w.Write([]byte(`{"name":"web"}`))
		case r.URL.Path == "/api/v1/apps/web/diagnose":
			_, _ = w.Write([]byte(`{"confidence":"medium"}`))
		default:
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{
				ID: "dep_1", ServiceName: "web", Status: "failed", Outcome: "failed",
				Failure: &apiclient.DeployFailure{Code: "oom_killed", Cause: "out of memory", SuggestedFix: "raise memory"},
			})
		}
	})
	args := map[string]any{"name": "web", "image": "nginx:1", "wait": true}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_app", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var got deployAppOutput
	decodeStructured(t, result, &got)
	if !posted || got.Wait == nil || got.Wait.Status != "failed" || got.Wait.Diagnosis == nil || got.Wait.Diagnosis.Class != "oom_killed" {
		t.Fatalf("got %+v", got)
	}
}

func TestDeployAppWithoutWaitDoesNotPoll(t *testing.T) {
	var polled bool
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// The dashboard address read builds web_url; it is not polling.
		if r.Method == http.MethodGet && r.URL.Path != "/api/v1/settings/dashboard-url" {
			polled = true
		}
		_, _ = w.Write([]byte(`{"name":"web"}`))
	})
	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_app", Arguments: map[string]any{"name": "web", "image": "nginx:1"}}); err != nil {
		t.Fatal(err)
	}
	if polled {
		t.Error("deploy_app polled without wait")
	}
}

// A second deploy lands between trigger and first poll: the wait must
// follow the attempt this call created, not whatever is newest.
func TestDeployAppWaitFollowsItsOwnAttempt(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/apps/web/deploys":
			_, _ = w.Write([]byte(`{"name":"web","deploy_id":"dep_mine"}`))
		case "/api/v1/apps/web/deploys/dep_mine":
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_mine", ServiceName: "web", Status: "succeeded", Outcome: "healthy"})
		default:
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_other", ServiceName: "web", Status: "failed", Outcome: "failed"})
		}
	})
	args := map[string]any{"name": "web", "image": "nginx:1", "wait": true}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_app", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var got deployAppOutput
	decodeStructured(t, result, &got)
	if got.Wait == nil || got.Wait.DeployID != "dep_mine" || got.Wait.Status != "healthy" || got.WaitNote != "" {
		t.Fatalf("wait = %+v note %q, want dep_mine healthy", got.Wait, got.WaitNote)
	}
}

func TestDeployAppWaitWithoutIDFallsBackAndSaysSo(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/apps/web/deploys" {
			_, _ = w.Write([]byte(`{"name":"web"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_1", ServiceName: "web", Status: "succeeded", Outcome: "healthy"})
	})
	args := map[string]any{"name": "web", "image": "nginx:1", "wait": true}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_app", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var got deployAppOutput
	decodeStructured(t, result, &got)
	if got.Wait == nil || got.Wait.DeployID != "dep_1" || got.WaitNote == "" {
		t.Fatalf("wait = %+v note %q, want latest fallback with a note", got.Wait, got.WaitNote)
	}
}

func TestWaitForDeployRidesOutFailedReads(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	cases := []struct {
		name  string
		drops int
		want  string
	}{
		{"recovers", 2, "healthy"},
		{"never answers", 1000, deployStillRunning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			calls := 0
			session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if calls++; calls <= tc.drops {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_9", ServiceName: "web", Status: "succeeded", Outcome: "healthy"})
			})
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_deploy", Arguments: map[string]any{"name": "web", "max_wait_seconds": 4}})
			if err != nil {
				t.Fatal(err)
			}
			var got waitForDeployOutput
			decodeStructured(t, result, &got)
			if result.IsError || got.Status != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestDeployAppSendsMessageAndLinksTheDashboard(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	var sent apiclient.DeployTriggerRequest
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/settings/dashboard-url":
			_, _ = w.Write([]byte(`{"effective_url":"https://dash.example.com"}`))
		case r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"name":"web","deploy_id":"dep_1"}`))
		default:
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_1", ServiceName: "web", Status: "succeeded", Outcome: "healthy"})
		}
	})
	args := map[string]any{"name": "web", "image": "nginx:1", "message": "fix checkout", "wait": true}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_app", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var got deployAppOutput
	decodeStructured(t, result, &got)
	const want = "https://dash.example.com/deployments?d=dep_1"
	if sent.Message != "fix checkout" || got.WebURL != want || got.Wait == nil || got.Wait.WebURL != want {
		t.Fatalf("sent %q, got %+v", sent.Message, got)
	}
}
