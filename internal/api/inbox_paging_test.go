package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestInboxCursorPagingAndResume(t *testing.T) {
	rt, adb, cookie := newInboxRouter(t)
	at := time.Now().Add(-time.Hour)
	record := func(rule string, when time.Time) {
		t.Helper()
		if err := adb.RecordHistory(context.Background(), alerting.HistoryEntry{At: when, RuleID: rule, RuleName: rule,
			Severity: alerting.SeverityCritical, Event: alerting.EventFired, Outcome: alerting.OutcomeSent}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(query string) []inboxItemResource {
		t.Helper()
		var out []inboxItemResource
		rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/inbox"+query, "")
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("list %q = %d %s", query, rec.Code, rec.Body.String())
		}
		return out
	}
	for _, rule := range []string{"a", "b", "c"} {
		record(rule, at)
	}

	seen := map[string]bool{}
	page := get("?limit=2")
	newest := page[0].Cursor
	for len(page) > 0 {
		for _, it := range page {
			if seen[it.ID] {
				t.Fatalf("item %s repeated", it.ID)
			}
			seen[it.ID] = true
		}
		next := page[len(page)-1].NextCursor
		if next == "" {
			break
		}
		page = get("?limit=2&before=" + next)
	}
	if len(seen) != 3 {
		t.Fatalf("paged %d items, want 3", len(seen))
	}

	record("d", at.Add(time.Second))
	record("e", at.Add(2*time.Second))
	got := get("?after=" + newest)
	if len(got) != 2 || got[0].RuleID != "d" || got[1].RuleID != "e" {
		t.Fatalf("after = %+v, want d then e", got)
	}

	for _, q := range []string{"?after=nope", "?before=nope", "?after=" + newest + "&before=" + newest} {
		if rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/inbox"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", q, rec.Code)
		}
	}
}
