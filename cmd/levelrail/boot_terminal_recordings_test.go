package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestTerminalRecordingEvictionIsAudited(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := db.CreateTerminalRecording(ctx, store.TerminalRecording{ID: "rec_1", AppName: "web", Actor: "sam", WrappedKey: []byte("k"), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTerminalRecordingChunk(ctx, "rec_1", store.TerminalRecordingChunk{Sealed: make([]byte, 100)}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishTerminalRecording(ctx, "rec_1", store.TerminalRecordingComplete, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if evicted, err := db.PruneTerminalRecordings(ctx, time.Time{}, 50, 0, terminalRecordingEvictedEntry); err != nil || len(evicted) != 1 {
		t.Fatalf("Prune() = %+v, %v, want one eviction", evicted, err)
	}

	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit entries = %+v, %v, want one", entries, err)
	}
	if e := entries[0]; e.Action != auditActionTerminalRecordingEvicted || !strings.Contains(e.Path, "rec_1") || !strings.Contains(e.Detail, `"app":"web"`) {
		t.Errorf("audit entry = %+v", e)
	}
}
