package objectstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func (e *archiveEnv) dailyPolicy(t *testing.T) store.LogArchivePolicy {
	t.Helper()
	p := e.policy(t, "web", time.Hour)
	p.IntervalSeconds = int64(24 * time.Hour / time.Second)
	if err := e.db.UpsertLogArchivePolicy(context.Background(), p); err != nil {
		t.Fatalf("UpsertLogArchivePolicy: %v", err)
	}
	return p
}

func (e *archiveEnv) webPolicy(t *testing.T) store.LogArchivePolicy {
	t.Helper()
	p, err := e.db.GetLogArchivePolicy(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetLogArchivePolicy: %v", err)
	}
	return p
}

// unreadableTarget fails to read one destination.
type unreadableTarget struct {
	TargetStore
	id string
}

func (u unreadableTarget) GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error) {
	if id == u.id {
		return store.BackupTarget{}, errors.New("unreadable")
	}
	return u.TargetStore.GetBackupTarget(ctx, id)
}

func TestRunDueRetriesFailedDailyRunFromOldWatermark(t *testing.T) {
	e := newArchiveEnv(t)
	e.writeLogs(t, "service:web", e.now.Add(-45*time.Minute))
	p := e.dailyPolicy(t)

	e.srv.FailPuts = true
	e.arc.RunDue(context.Background())
	e.srv.FailPuts = false
	if got := e.webPolicy(t); got.LastError == "" || got.WatermarkNs != p.WatermarkNs {
		t.Fatalf("after failed run = %+v", got)
	}

	e.now = e.now.Add(e.arc.Opts.RetryAfter - time.Minute)
	e.arc.RunDue(context.Background())
	if len(e.srv.Keys()) != 0 {
		t.Fatalf("retried before the retry delay: %v", e.srv.Keys())
	}

	e.now = e.now.Add(48 * time.Hour)
	e.arc.RunDue(context.Background())
	if got := e.webPolicy(t); got.LastError != "" || got.WatermarkNs != e.now.UnixNano() {
		t.Fatalf("after retry = %+v", got)
	}
	if got := e.readLines(t); got != 1 {
		t.Fatalf("lines = %d, want 1", got)
	}
}

func TestRunDueDailyIntervalLeavesNoGap(t *testing.T) {
	e := newArchiveEnv(t)
	e.dailyPolicy(t)
	e.arc.RunDue(context.Background())

	// Written just after the first run, more than a day before the next one.
	e.writeLogs(t, "service:web", e.now.Add(30*time.Second))
	e.now = e.now.Add(24*time.Hour + 2*time.Minute)
	e.arc.RunDue(context.Background())

	if got := e.readLines(t); got != 1 {
		t.Fatalf("lines = %d, want 1", got)
	}
	if got := e.webPolicy(t); got.WatermarkNs != e.now.UnixNano() {
		t.Fatalf("watermark = %d, want %d", got.WatermarkNs, e.now.UnixNano())
	}
}

func TestPruneSkipsOnlyEnabledAppPolicyInSameBucket(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		enabled  bool
		wantKept bool
	}{
		{name: "same destination", target: "bkt_1", enabled: true, wantKept: true},
		{name: "disabled", target: "bkt_1", enabled: false},
		{name: "other bucket", target: "bkt_2", enabled: true},
		{name: "same bucket under another destination", target: "bkt_3", enabled: true, wantKept: true},
		{name: "unreadable destination", target: "bkt_2", enabled: true, wantKept: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newArchiveEnv(t)
			ctx := context.Background()
			for id, bucket := range map[string]string{"bkt_2": "other", "bkt_3": "logs"} {
				if err := e.db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: "custom", Endpoint: e.srv.URL, Region: "auto", Bucket: bucket, CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
					t.Fatalf("SaveBackupTarget: %v", err)
				}
			}
			e.srv.Put("log-archive/service/web/2026/09/14/00/1.ndjson.gz", []byte("x"), e.now.Add(-10*24*time.Hour))
			own := e.policy(t, "web", time.Hour)
			own.TargetID, own.Enabled = tt.target, tt.enabled
			if err := e.db.UpsertLogArchivePolicy(ctx, own); err != nil {
				t.Fatalf("UpsertLogArchivePolicy: %v", err)
			}
			global := e.policy(t, "", time.Hour)
			global.RetentionDays = 7

			cl, _, err := e.arc.Clients.Client(ctx, "bkt_1")
			if err != nil {
				t.Fatal(err)
			}
			if tt.name == "unreadable destination" {
				e.arc.Clients.Store = unreadableTarget{TargetStore: e.arc.Clients.Store, id: tt.target}
			}
			if err := e.arc.prune(ctx, cl, global); err != nil {
				t.Fatalf("prune: %v", err)
			}
			if kept := strings.Contains(strings.Join(e.srv.Keys(), " "), "/1.ndjson.gz"); kept != tt.wantKept {
				t.Fatalf("kept = %v, want %v", kept, tt.wantKept)
			}
		})
	}
}
