package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/ctwatch"
)

type flakyHistoryInbox struct {
	InboxStore
	failures int
	rows     []alerting.HistoryEntry
}

func (f *flakyHistoryInbox) ListHistory(context.Context, alerting.HistoryFilter) ([]alerting.HistoryEntry, error) {
	if f.failures > 0 {
		f.failures--
		return nil, errors.New("database is locked")
	}
	return f.rows, nil
}

func (f *flakyHistoryInbox) RecordHistory(context.Context, alerting.HistoryEntry) error { return nil }

func TestCTWatchRetriesFailedNoticeSeed(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.inbox = &flakyHistoryInbox{failures: 1, rows: []alerting.HistoryEntry{{RuleID: ctWatchRuleID, ResourceID: "ct:shop.example.com/01"}}}
	findings := []ctWatchFinding{{Finding: ctwatch.Finding{Domain: "shop.example.com", Serial: "01"}}}
	for pass := 1; pass <= 2; pass++ {
		if got := rt.ctWatchRecordState(context.Background(), findings, 1, nil); len(got) != 0 {
			t.Fatalf("pass %d repeated an already sent notice: %+v", pass, got)
		}
	}
}
