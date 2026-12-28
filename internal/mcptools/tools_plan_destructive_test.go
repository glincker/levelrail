package mcptools

import (
	"net/http"
	"strings"
	"testing"
)

func TestPlanDestructiveTools(t *testing.T) {
	replies := map[string]string{
		"/api/v1/databases/pg":                              `{"name":"pg","engine":"postgres","version":"16"}`,
		"/api/v1/nodes/n1/drain-plan":                       `{"node_id":"n1","moves":1,"stays":1,"items":[{"kind":"app","name":"web","target_node":{"id":"n2","name":"two"}},{"kind":"database","name":"pg","reason":"holds data"}]}`,
		"/api/v1/system/prune/plan":                         `{"containers_removed":["old"],"images_removed":["sha256:gone"],"volumes_removed":["anon1"],"build_cache_reclaimed_bytes":5}`,
		"/api/v1/images":                                    `{"images":[{"id":"sha256:gone","tags":["a:0"]},{"id":"sha256:kept","protected":true}]}`,
		"/api/v1/builds/cache":                              `{"supported":true,"total_bytes":9,"reclaimable_bytes":5}`,
		"/api/v1/storage/buckets":                           `[{"id":"b1","name":"media","env_keys":["S3_BUCKET"],"apps":[{"app_name":"web"}]}]`,
		"/api/v1/apps/web/previews":                         `[{"pr_number":7,"state":"running","ephemeral_databases":[{"database_name":"pr7db"}]}]`,
		"/api/v1/system/volumes/v/fs-snapshots/s1/rollback": `{"destroys":["s2"],"used_by":["web-1"]}`,
		"/api/v1/apps/web/compose/move/preview":             `{"allowed":false,"order":["db","api"],"services":[{"resource":"api","to_node_id":"n2","refusal":"no room"}]}`,
	}
	tests := []struct {
		tool        string
		args        map[string]any
		want        []string
		wantBlocked bool
	}{
		{"stop_database", map[string]any{"name": "pg"}, []string{"container is removed", "unknown"}, false},
		{"drain_node", map[string]any{"id": "n1"}, []string{"database.pg", "stays: holds data", "moves to two"}, false},
		{"prune_system", nil, []string{"container.old", "image.sha256:gone", "volume.anon1", "containers_removed", "unknown"}, false},
		{"apply_image_gc", nil, []string{"image.sha256:gone", "up to 1 images"}, false},
		{"apply_build_cache_prune", nil, []string{"up to 5 of 9 bytes"}, false},
		{"unbind_storage_bucket", map[string]any{"app": "web", "bucket_id": "b1"}, []string{"S3_BUCKET", "unbound"}, false},
		{"teardown_preview", map[string]any{"name": "web", "pr_number": 7}, []string{"database.pr7db", "removed with its data"}, false},
		{"rollback_volume_snapshot", map[string]any{"volume": "v", "snapshot": "s1"}, []string{"snapshot.s2", "web-1"}, false},
		{"move_compose_stack", map[string]any{"name": "web", "node_id": "n2"}, []string{"db, api", "no room"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.tool, func(t *testing.T) {
			rec := &callRecorder{}
			s := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				rec.record(r)
				body, ok := replies[r.URL.Path]
				// Links are unreadable on purpose: the plan must say unknown.
				if !ok {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			})
			got := callPlan(t, s, tc.tool, tc.args)
			if !got.Plannable || got.Executed || got.Blocked != tc.wantBlocked {
				t.Fatalf("flags wrong: %+v", got)
			}
			text := mustJSON(t, got)
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("plan lacks %q: %s", w, text)
				}
			}
			for _, c := range rec.snapshot() {
				if c.method != http.MethodGet {
					t.Errorf("plan made a mutating call: %s %s", c.method, c.path)
				}
			}
		})
	}
}
