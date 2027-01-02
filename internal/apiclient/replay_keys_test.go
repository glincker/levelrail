package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReplayKeys(t *testing.T) {
	var got string
	replays := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Idempotency-Key")
		if got != "" {
			w.Header().Set("Idempotent-Replayed", "true")
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t", WithReplayKeys(func(string, []byte) string { return "auto" }, func() { replays++ }))

	for _, tc := range []struct {
		name, method, path string
		body               any
		ctx                context.Context
		want               string
	}{
		{"restore", http.MethodPost, "/api/v1/databases/main/restore", nil, context.Background(), "auto"},
		{"rerun with query", http.MethodPost, "/api/v1/apps/web/pipeline-runs/1/rerun?failed=true", nil, context.Background(), "auto"},
		{"explicit key wins", http.MethodPost, "/api/v1/jobs/runs", nil, WithIdempotencyKey(context.Background(), "mine"), "mine"},
		{"dry run", http.MethodPost, "/api/v1/databases/main/restore-table", map[string]bool{"dry_run": true}, context.Background(), ""},
		{"backup repeats", http.MethodPost, "/api/v1/databases/main/backups", nil, context.Background(), ""},
		{"restart repeats", http.MethodPost, "/api/v1/databases/main/restart", nil, context.Background(), ""},
		{"job run repeats", http.MethodPost, "/api/v1/jobs/runs", nil, context.Background(), ""},
		{"unsupported route", http.MethodPost, "/api/v1/system/restart", nil, context.Background(), ""},
		{"read", http.MethodGet, "/api/v1/databases/main/backups", nil, context.Background(), ""},
	} {
		if err := c.do(tc.ctx, tc.method, tc.path, tc.body, nil); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: key %q, want %q", tc.name, got, tc.want)
		}
	}
	if replays != 2 { // the two auto keyed rows, not the explicit one
		t.Errorf("replay notices = %d, want 2", replays)
	}
}

func TestReplayKeys_NeverResends(t *testing.T) {
	for _, drop := range []bool{false, true} {
		posts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				_, _ = w.Write([]byte("{}"))
				return
			}
			posts++
			if drop {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(http.StatusBadGateway)
		}))
		c := NewClient(srv.URL, "t", WithRetry(RetryPolicy{MaxRetries: 3, MaxWait: time.Second, BaseDelay: time.Millisecond}),
			WithReplayKeys(func(string, []byte) string { return "auto" }, func() {}))
		// A read first leaves a reused connection, the case net/http resends on.
		if err := c.do(context.Background(), http.MethodGet, "/api/v1/databases", nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := c.do(context.Background(), http.MethodPost, "/api/v1/databases/main/restore", nil, nil); err == nil {
			t.Fatalf("drop=%v: want an error", drop)
		}
		srv.Close()
		if posts != 1 {
			t.Errorf("drop=%v: %d posts, want 1", drop, posts)
		}
	}
}
