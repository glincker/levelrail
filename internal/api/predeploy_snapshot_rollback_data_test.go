package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRollbackWithDataGates(t *testing.T) {
	snap := store.PredeploySnapshot{DatabaseName: "main", CreatedAt: "2026-01-01T10:00:00Z", SizeBytes: 42}

	// Refused without a snapshot, with a typed code.
	status, code, _ := checkRollbackDataRequest("web", nil, rollbackWithDataRequest{Confirm: "web"})
	if status != http.StatusConflict || code != errCodeRollbackNoSnapshot {
		t.Fatalf("no snapshot: got %d %q", status, code)
	}
	// A dry run needs no confirm, a real run does.
	if status, _, _ := checkRollbackDataRequest("web", []store.PredeploySnapshot{snap}, rollbackWithDataRequest{DryRun: true}); status != 0 {
		t.Fatalf("dry run refused: %d", status)
	}
	status, code, _ = checkRollbackDataRequest("web", []store.PredeploySnapshot{snap}, rollbackWithDataRequest{Confirm: "other"})
	if status != http.StatusBadRequest || code != errCodeRollbackConfirmRequired {
		t.Fatalf("wrong confirm: got %d %q", status, code)
	}
	if status, _, _ := checkRollbackDataRequest("web", []store.PredeploySnapshot{snap}, rollbackWithDataRequest{Confirm: "web"}); status != 0 {
		t.Fatalf("typed confirm refused: %d", status)
	}
}

func TestRollbackWithDataPreviewAndNewName(t *testing.T) {
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	items := previewRollbackData([]store.PredeploySnapshot{{DatabaseName: "main", CreatedAt: at.Format(time.RFC3339), SizeBytes: 7}}, at.Add(90*time.Minute))
	if len(items) != 1 || items[0].MinutesSinceSnapshot != 90 || items[0].WritesSince != "unknown" {
		t.Fatalf("preview: %+v", items)
	}
	// Restores go to a fresh name, never the original.
	n, err := newRestoredDatabaseName("main")
	if err != nil || n == "main" || !strings.HasPrefix(n, "main-rb-") {
		t.Fatalf("new name %q err %v", n, err)
	}
}
