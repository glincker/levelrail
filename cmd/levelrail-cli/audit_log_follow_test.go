package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFollowAuditLogPrintsEachEntryOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entry := func(id, at string) auditLogEntryResource {
		return auditLogEntryResource{ID: id, CreatedAt: at}
	}
	a, b, c := entry("aud_a", "2026-01-01T00:00:01Z"), entry("aud_b", "2026-01-01T00:00:02Z"), entry("aud_c", "2026-01-01T00:00:03Z")
	pages := [][]auditLogEntryResource{{b, a}, {c, b}, {c}}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		page := pages[min(calls, len(pages)-1)]
		calls++
		if calls > len(pages) {
			cancel()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()

	var out bytes.Buffer
	client := apiClientFromFlags("levelrail-cli-test", srv.URL, "", "", envMap())
	if err := followAuditLog(ctx, client, listAuditLogOptions{}, time.Millisecond, outputFlags{}, &out); err != nil {
		t.Fatalf("followAuditLog: %v", err)
	}
	for _, id := range []string{"aud_a", "aud_b", "aud_c"} {
		if n := strings.Count(out.String(), id); n != 1 {
			t.Errorf("%s printed %d times, want 1: %q", id, n, out.String())
		}
	}
}
