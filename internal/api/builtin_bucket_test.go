package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuiltinBucketDeleteReportsPending(t *testing.T) {
	e, _ := newBucketEnv(t)
	e.rt.SetStorage(StorageDeps{Options: e.db, Buckets: e.db, Objects: e.db})
	if _, err := e.db.CreateBuiltinBucket(context.Background(), store.StorageBucket{ID: "sb_b", Name: "media", BackendBucket: "lr-01"}); err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	rec := e.do(t, http.MethodDelete, "/api/v1/storage/buckets/sb_b?purge=true", "")
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"state":"deleting"`) {
		t.Fatalf("status = %d body = %s, want 202 deleting", rec.Code, rec.Body.String())
	}
}

func TestBuiltinBucketPendingAsksToRetry(t *testing.T) {
	e, _ := newBucketEnv(t)
	if _, err := e.db.CreateBuiltinBucket(context.Background(), store.StorageBucket{ID: "sb_p", Name: "media", BackendBucket: "lr-01"}); err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	rec := e.do(t, http.MethodGet, "/api/v1/storage/buckets/sb_p/objects", "")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "being set up") {
		t.Fatalf("status = %d body = %s, want retryable 503", rec.Code, rec.Body.String())
	}
}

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
