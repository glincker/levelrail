package cleanup_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cleanup"
	"github.com/glincker/levelrail/internal/store"
)

func (e *retentionEnv) stamp(days int) string { return e.ago(days).Format(time.RFC3339Nano) }

func (e *retentionEnv) ids(t *testing.T, q string) string {
	t.Helper()
	var s string
	if err := e.db.QueryRowContext(context.Background(), "SELECT COALESCE(GROUP_CONCAT(id), '') FROM ("+q+" ORDER BY id)").Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *retentionEnv) target(t *testing.T, id string) cleanup.Target {
	t.Helper()
	tg, ok := e.reg.Get(id)
	if !ok {
		t.Fatalf("target %s not registered", id)
	}
	return tg
}

func TestFailedCallsRuleKeepsReplayableAndNewest(t *testing.T) {
	e := newRetentionEnv(t)
	ctx := context.Background()
	for _, c := range []struct {
		id, fn, status string
		age            int
	}{
		{"a-old", "a", "dead", 90}, {"a-recent", "a", "dead", 5}, {"a-queued", "a", "queued", 90},
		{"b-only", "b", "dead", 90}, {"c-old", "c", "dead", 100}, {"c-older", "c", "dead", 120},
	} {
		e.exec(t, `INSERT INTO function_invocations (id, function, source, status, max_attempts, next_attempt_at, created_at, updated_at)
			VALUES (?, ?, 'webhook', ?, 3, ?, ?, ?)`, c.id, c.fn, c.status, e.stamp(c.age), e.stamp(c.age), e.stamp(c.age))
	}
	tg := e.target(t, cleanup.TargetFailedCalls)
	imp, err := tg.Preview(ctx, retentionTestDays)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Rows != 2 || e.count(t, "function_invocations") != 6 {
		t.Fatalf("preview rows = %d, stored = %d", imp.Rows, e.count(t, "function_invocations"))
	}
	if res := tg.Run(ctx, retentionTestDays, cleanup.RunOptions{}); res.Err != nil || res.Rows != 2 {
		t.Fatalf("run = %+v", res)
	}
	if got := e.ids(t, "SELECT id FROM function_invocations"); got != "a-queued,a-recent,b-only,c-old" {
		t.Fatalf("kept %q", got)
	}
}

func TestUsedLinksRuleKeepsOpenAndLiveSessionLinks(t *testing.T) {
	e := newRetentionEnv(t)
	old, future := e.stamp(90), e.now.Add(24*time.Hour).Format(time.RFC3339Nano)
	e.seedTables(t, func(exec func(string, ...any)) {
		exec(`INSERT INTO theauth_sessions (id, user_id, token_hash, created_at, expires_at) VALUES ('live', 'u', x'01', 1, ?)`, e.now.Add(time.Hour).UnixMicro())
		for _, l := range []struct{ id, expires, used, session string }{
			{"open", future, "", ""}, {"used", old, old, ""}, {"expired", old, "", ""},
			{"used-live", old, old, "live"}, {"used-gone", old, old, "gone"},
		} {
			exec(`INSERT INTO login_links (id, token_hash, user_id, minted_by, created_at, expires_at, used_at, session_id)
				VALUES (?, ?, 'u', 'u', ?, ?, NULLIF(?, ''), ?)`, l.id, l.id, old, l.expires, l.used, l.session)
		}
		exec(`INSERT INTO session_activity (session_id, user_id, last_seen_at) VALUES ('live', 'u', ?), ('gone', 'u', ?)`,
			e.ago(90).Unix(), e.ago(90).Unix())
	})
	res := e.target(t, cleanup.TargetUsedLinks).Run(context.Background(), retentionTestDays, cleanup.RunOptions{})
	if res.Err != nil || res.Rows != 4 {
		t.Fatalf("run = %+v", res)
	}
	if got := e.ids(t, "SELECT id FROM login_links"); got != "open,used-live" {
		t.Fatalf("kept links %q", got)
	}
	if got := e.ids(t, "SELECT session_id AS id FROM session_activity"); got != "live" {
		t.Fatalf("kept activity %q", got)
	}
}

func TestHistoryDeleteBatchesAndKeepsNewestSyncRun(t *testing.T) {
	e := newRetentionEnv(t)
	ctx := context.Background()
	for i := range 5 {
		e.exec(t, `INSERT INTO hub_sync_runs (id, batch_id, org_id, provider, kind, started_at, finished_at, status)
			VALUES (?, 'b', 'o', 'cloudflare', 'zone', ?, ?, 'success')`, fmt.Sprintf("r%d", i), e.stamp(90-i), e.stamp(90-i))
	}
	n, err := e.db.RetentionDeleteOlder(ctx, store.RetentionHubSyncRuns, e.ago(retentionTestDays), 2)
	if err != nil || n != 4 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if got := e.ids(t, "SELECT id FROM hub_sync_runs"); got != "r4" {
		t.Fatalf("kept %q", got)
	}
	usage, err := e.db.HistoryUsage(ctx, cleanup.HistoryTables())
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 1 || usage[0].Table != "hub_sync_runs" || usage[0].Rows != 1 || usage[0].Oldest == nil {
		t.Fatalf("usage = %+v", usage)
	}
}
