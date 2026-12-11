package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuiltinBucketRowsAreHiddenAndRemoteAppsRefused(t *testing.T) {
	ctx := context.Background()
	e, _ := newBucketEnv(t)
	e.rt.SetLocalNodeID("node-1")
	if _, err := e.db.CreateBuiltinBucket(ctx, store.StorageBucket{ID: "sb_b", Name: "media", BackendBucket: "lr-01"}); err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	if err := e.db.SaveDesiredService(ctx, store.DesiredService{Name: "far", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("SaveDesiredService: %v", err)
	}
	if err := e.db.UpdateServiceNode(ctx, "far", "node-2"); err != nil {
		t.Fatalf("UpdateServiceNode: %v", err)
	}
	id := store.BuiltinTargetID("sb_b")
	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"get", http.MethodGet, "/api/v1/backup-targets/" + id, "", http.StatusNotFound},
		{"delete", http.MethodDelete, "/api/v1/backup-targets/" + id, "", http.StatusNotFound},
		{"shared bucket", http.MethodPost, "/api/v1/storage/buckets", `{"name":"other","target_id":"` + id + `"}`, http.StatusBadRequest},
		{"remote app", http.MethodPut, "/api/v1/apps/far/buckets/sb_b", "", http.StatusConflict},
		{"local app", http.MethodPut, "/api/v1/apps/web/buckets/sb_b", "", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := e.do(t, tt.method, tt.path, tt.body); rec.Code != tt.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
