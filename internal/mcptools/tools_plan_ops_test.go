package mcptools

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPlanOpsTools(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/deploy-freeze"):
			_, _ = w.Write([]byte(`{}`))
		case p == "/api/v1/apps/web/deploys/ok":
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "ok", Image: "acme/web:0", Status: "succeeded"})
		case p == "/api/v1/apps/web/deploys/bad":
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "bad", Image: "acme/web:9", Status: "failed"})
		case p == "/api/v1/apps/web/sleep":
			_, _ = w.Write([]byte(`{"enabled":true}`))
		case p == "/api/v1/apps/web/loadbalancer":
			_, _ = w.Write([]byte(`{"configured":true,"config":{"algorithm":"least_conn"}}`))
		case p == "/api/v1/apps/plain/loadbalancer":
			_, _ = w.Write([]byte(`{"configured":false}`))
		case p == "/api/v1/models/chat":
			_, _ = w.Write([]byte(`{"name":"chat","engine":"vllm","model":"llama"}`))
		case strings.HasPrefix(p, "/api/v1/apps/") && strings.Count(p, "/") == 4:
			_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "acme/web:1"})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}
	tests := []struct {
		name        string
		tool        string
		args        map[string]any
		wantChanges []PlanChange
		wantBlocked bool
	}{
		{"rollback to a succeeded deploy", "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "ok"},
			[]PlanChange{{"image", "acme/web:1", "acme/web:0"}}, false},
		{"rollback to a failed deploy is blocked", "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "bad"},
			[]PlanChange{{"image", "acme/web:1", "acme/web:9"}}, true},
		{"sleep now", "set_app_sleep", map[string]any{"name": "web", "action": "now"},
			[]PlanChange{{"sleep", "enabled", "asleep"}}, false},
		{"sleep disable", "set_app_sleep", map[string]any{"name": "web", "action": "disable"},
			[]PlanChange{{"sleep", "enabled", "disabled"}}, false},
		{"balancer algorithm change", "set_app_load_balancer", map[string]any{"name": "web", "config": map[string]any{"algorithm": "ip_hash"}},
			[]PlanChange{{"load_balancer.algorithm", "least_conn", "ip_hash"}}, false},
		{"balancer new", "set_app_load_balancer", map[string]any{"name": "plain", "config": map[string]any{"algorithm": "weighted"}},
			[]PlanChange{{"load_balancer", "none (one upstream)", "weighted"}}, false},
		{"balancer unchanged", "set_app_load_balancer", map[string]any{"name": "web", "config": map[string]any{"algorithm": "least_conn"}}, nil, false},
		{"clear balancer", "clear_app_load_balancer", map[string]any{"name": "web"},
			[]PlanChange{{"load_balancer", "least_conn", "none (one upstream)"}}, false},
		{"clear absent balancer", "clear_app_load_balancer", map[string]any{"name": "plain"}, nil, false},
		{"delete model", "delete_model", map[string]any{"name": "chat"},
			[]PlanChange{{"model.chat", "deployed llama on vllm", "deleted"}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &callRecorder{}
			s := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				rec.record(r)
				handler(w, r)
			})
			got := callPlan(t, s, tc.tool, tc.args)
			if !got.Plannable || !got.DryRun || got.Executed || got.Blocked != tc.wantBlocked {
				t.Fatalf("flags wrong: %+v", got)
			}
			if !slices.Equal(got.Changes, tc.wantChanges) {
				t.Errorf("changes = %+v, want %+v", got.Changes, tc.wantChanges)
			}
			for _, c := range rec.snapshot() {
				if c.method != http.MethodGet {
					t.Errorf("plan made a mutating call: %s %s", c.method, c.path)
				}
			}
		})
	}
}

func TestPlan_UnreadableFreezeStateBlocks(t *testing.T) {
	s := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/deploy-freeze"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"store down"}`))
		case strings.HasSuffix(p, "/deploys/ok"):
			_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "ok", Image: "acme/web:0", Status: "succeeded"})
		default:
			_ = json.NewEncoder(w).Encode(apiclient.AppResource{Name: "web", Image: "acme/web:1"})
		}
	})
	tests := []struct {
		name string
		tool string
		args map[string]any
		want []string
	}{
		{"deploy", "deploy_app", map[string]any{"name": "web", "image": "acme/web:2"}, []string{freezeUnknownBlocker}},
		{"rollback", "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "ok"}, []string{freezeUnknownBlocker}},
		{"rollback with override", "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "ok", "override_freeze": true, "override_reason": "known good"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := callPlan(t, s, tc.tool, tc.args)
			if got.Blocked != (len(tc.want) > 0) || !slices.Equal(got.Blockers, tc.want) {
				t.Fatalf("blocked = %v blockers = %v, want %v", got.Blocked, got.Blockers, tc.want)
			}
		})
	}
}
