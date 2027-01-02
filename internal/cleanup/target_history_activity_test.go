package cleanup_test

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cleanup"
)

func TestHistoryKeepsLiveSilencesRecentActivityAndNewestRecovery(t *testing.T) {
	e := newRetentionEnv(t)
	sec := func(days int) string { return e.ago(days).UTC().Format(time.RFC3339) }
	for _, s := range []struct{ id, until string }{
		{"ended-old", sec(400)}, {"ended-recent", sec(10)}, {"live", sec(-10)}, {"forever", ""},
	} {
		e.exec(t, `INSERT INTO silences (id, issue_key, created_by, until, created_at) VALUES (?, 'k', 'u', NULLIF(?, ''), ?)`, s.id, s.until, sec(500))
	}
	for id, days := range map[string]int{"old": 400, "recent": 10} {
		e.exec(t, `INSERT INTO team_events (id, team_id, action, created_at) VALUES (?, 't', 'a', ?)`, id, e.ago(days).UTC().Format(time.RFC3339Nano))
	}
	for _, r := range []struct {
		id, finished string
		days         int
	}{{"old", sec(500), 500}, {"unfinished", "", 450}, {"newest", sec(400), 400}} {
		e.exec(t, `INSERT INTO rehydrate_runs (id, state, started_at, finished_at, report) VALUES (?, 's', ?, ?, '{}')`, r.id, sec(r.days), r.finished)
	}

	for _, id := range []string{cleanup.TargetTeamActivity, cleanup.TargetRunHistory} {
		if res := e.target(t, id).Run(context.Background(), 365, cleanup.RunOptions{}); res.Err != nil {
			t.Fatalf("run %s: %v", id, res.Err)
		}
	}

	for table, want := range map[string]string{
		"silences":       "ended-recent,forever,live",
		"team_events":    "recent",
		"rehydrate_runs": "newest,unfinished",
	} {
		if got := e.ids(t, "SELECT id FROM "+table); got != want {
			t.Errorf("%s kept %q, want %q", table, got, want)
		}
	}
}
