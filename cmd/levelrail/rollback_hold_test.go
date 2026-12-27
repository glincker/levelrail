package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgradesched"
)

type rollbackHoldHost struct {
	upgradesched.Host
	latest string
}

func (h rollbackHoldHost) Latest(context.Context) (upgradesched.Candidate, bool, error) {
	return upgradesched.Candidate{Tag: h.latest, PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, true, nil
}

func (rollbackHoldHost) Plan(context.Context, string) (upgradesched.Plan, error) {
	return upgradesched.Plan{CanApply: true, NotesAvailable: true}, nil
}

func TestRollbackHold(t *testing.T) {
	tests := []struct {
		name, left, to, latest string
		wantHeld               bool
	}{
		{"left release is held", "v2.0.2", "v2.0.1", "v2.0.2", true},
		{"version without v prefix", "2.0.2", "2.0.1", "v2.0.2", true},
		{"newer release is still scheduled", "v2.0.2", "v2.0.1", "v2.0.3", false},
		{"restoring a newer release holds nothing", "v2.0.1", "v2.0.2", "v2.0.3", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			live := filepath.Join(t.TempDir(), storeFilename)
			db, err := store.Open(ctx, live)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if err := db.UpdateUpgradePolicy(ctx, store.UpgradePolicy{Mode: "any", WindowCron: "0 3 * * *", WindowDurationSeconds: 7200, WindowTimezone: "UTC", NotifyChannelIDs: "[]"}); err != nil {
				t.Fatal(err)
			}
			recordRollbackHold(ctx, live, tc.left, tc.to, slog.New(slog.NewTextHandler(io.Discard, nil)))
			n := 0
			s := &upgradesched.Scheduler{
				Store: db, Host: rollbackHoldHost{latest: tc.latest}, Config: upgradesched.DefaultConfig(),
				Now: time.Now, Current: func() string { return "v2.0.1" },
				Audit: func(context.Context, string) {},
				NewID: func() string { n++; return "us_" + strconv.Itoa(n) },
			}
			if err := s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			active, err := db.ActiveUpgradeSchedule(ctx)
			if err != nil {
				t.Fatal(err)
			}
			policy, err := db.GetUpgradePolicy(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if held := strings.Contains(policy.Decision, "apply it manually"); held != tc.wantHeld || (active == nil) != tc.wantHeld {
				t.Fatalf("decision %q schedule %+v, want held=%v", policy.Decision, active, tc.wantHeld)
			}
		})
	}
}
