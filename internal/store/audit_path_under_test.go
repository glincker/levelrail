package store

import (
	"context"
	"strconv"
	"testing"
	"time"
)

func TestListAuditEntries_PathUnder(t *testing.T) {
	db := openTestDB(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	paths := []string{
		"/api/v1/apps/web",
		"/api/v1/apps/web/env",
		"/api/v1/apps/web-2",
		"/api/v1/apps/web-2/env",
		"/api/v1/apps/we",
	}
	for i, p := range paths {
		e := testAuditEntry("aud_under"+strconv.Itoa(i), FormatAuditTime(base.Add(time.Duration(i)*time.Minute)))
		e.Path = p
		if err := db.SaveAuditEntry(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListAuditEntries(context.Background(), 50, nil, AuditEntryFilter{PathUnder: "/api/v1/apps/web/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != paths[1] || got[1].Path != paths[0] {
		t.Fatalf("path under web = %+v, want the app path and its child, newest first", got)
	}
}
