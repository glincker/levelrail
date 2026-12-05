package incident

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAlertSyncReopenNotesCapped(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC()
	rules := []AlertRule{{ID: "r1", Name: "disk", App: "web", Critical: true}}
	a := &AlertSync{Config: Config{ReopenWindow: 10 * time.Minute, OpenMax: 10, ReopenNotesPerHour: 2}, Store: db,
		Rules:  func(context.Context) ([]AlertRule, error) { return rules, nil },
		Policy: func(context.Context) AlertPolicy { return AlertPolicy{Enabled: true, PerHour: 5} },
		Now:    func() time.Time { return now }}
	for range 5 {
		for _, firing := range []bool{true, false} {
			now = now.Add(time.Minute)
			since := now
			rules[0].Firing, rules[0].FiringSince = firing, &since
			if err := a.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	incs, err := db.ListInternalStatusIncidents(ctx, 10)
	if err != nil || len(incs) != 1 {
		t.Fatalf("incidents = %d (%v)", len(incs), err)
	}
	entries, err := db.ListIncidentTimeline(ctx, incs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Body, reopenPrefix) {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("reopen notes = %d, want 2", n)
	}
}
