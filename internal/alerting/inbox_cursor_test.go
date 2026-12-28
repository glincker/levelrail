package alerting

import (
	"context"
	"testing"
	"time"
)

func TestInboxHiddenRowsDoNotShortenPages(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	for i := range 12 {
		app := "mine"
		if i%3 != 0 {
			app = "theirs"
		}
		seedHistory(t, db, now.Add(-time.Duration(i)*time.Minute), app, SeverityCritical, []string{EventFired, EventFlapping}[i/3%2], OutcomeSent)
	}
	items, err := db.ListInbox(context.Background(), "user:a", InboxFilter{Limit: 3, CanSee: func(app string) bool { return app == "mine" }})
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, it := range items {
		rows += 1 + it.Repeats
	}
	if rows != 3 {
		t.Fatalf("visible rows = %d, want a full page of 3", rows)
	}
}

func TestInboxAfterOrdersTrimmedFractionsByTime(t *testing.T) {
	db := newTestDB(t)
	base := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	first := seedHistory(t, db, base, "web", SeverityCritical, EventFired, OutcomeSent)
	second := seedHistory(t, db, base.Add(120*time.Millisecond), "web", SeverityCritical, EventFired, OutcomeSent)
	third := seedHistory(t, db, base.Add(123*time.Millisecond), "web", SeverityCritical, EventFired, OutcomeSent)

	items, err := db.ListInbox(context.Background(), "user:a", InboxFilter{After: &InboxCursor{At: base, ID: first}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != second || items[1].ID != third {
		t.Fatalf("after = %+v, want %s then %s", items, second, third)
	}
}
