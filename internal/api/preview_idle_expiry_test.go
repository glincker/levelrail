package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewIdleDecisionNoticeBeforeDelete(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	idle, grace := 3*24*time.Hour, 24*time.Hour
	p := store.PreviewEnvironment{UpdatedAt: now.Add(-4 * 24 * time.Hour).Format(time.RFC3339Nano)}

	if got := previewIdleDecision(p, 0, grace, now, time.Time{}); got != previewIdleNone {
		t.Fatalf("off: got %v", got)
	}
	fresh := store.PreviewEnvironment{UpdatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano)}
	if got := previewIdleDecision(fresh, idle, grace, now, time.Time{}); got != previewIdleNone {
		t.Fatalf("fresh: got %v", got)
	}
	if got := previewIdleDecision(p, idle, grace, now, time.Time{}); got != previewIdleNotice {
		t.Fatalf("idle, no notice: got %v, want notice before any delete", got)
	}
	if got := previewIdleDecision(p, idle, grace, now.Add(time.Hour), now); got != previewIdleNone {
		t.Fatalf("inside grace: got %v", got)
	}
	if got := previewIdleDecision(p, idle, grace, now.Add(grace), now); got != previewIdleDelete {
		t.Fatalf("after grace: got %v", got)
	}
	redeployed := store.PreviewEnvironment{UpdatedAt: now.Add(time.Minute).Format(time.RFC3339Nano)}
	if got := previewIdleDecision(redeployed, idle, grace, now.Add(grace), now); got != previewIdleNone {
		t.Fatalf("redeployed: got %v", got)
	}
}

type failingIdleAudit struct{ AuditStore }

func (failingIdleAudit) SaveAuditEntry(context.Context, store.AuditEntry) error {
	return errors.New("audit disk full")
}

func idlePreviewRouter(t *testing.T) (*Router, *store.DB, store.PreviewEnvironment) {
	t.Helper()
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	for k, v := range map[string]string{KeyPreviewIdleDays: "2", KeyPreviewIdleGraceHours: "1"} {
		if err := rt.runtimeSettings.SetDefault(k, v); err != nil {
			t.Fatalf("SetDefault(%s): %v", k, err)
		}
	}
	rt.previewTTL = 1000 * time.Hour
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("opened: %d", rec.Code)
	}
	p, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatal(err)
	}
	p.Status = store.PreviewStatusActive
	p.UpdatedAt = time.Now().UTC().Add(-3 * 24 * time.Hour).Format(time.RFC3339Nano)
	if err := db.UpdatePreviewEnvironment(ctx, *p); err != nil {
		t.Fatal(err)
	}
	return rt, db, *p
}

func TestPreviewIdleSweepNoticeGuardsAndAuditFailure(t *testing.T) {
	rt, db, p := idlePreviewRouter(t)
	ctx := context.Background()
	t.Cleanup(func() { previewIdleForget(p.ID) })

	// A failed audit write stores no notice, so no delete can follow.
	orig := rt.auditLog
	rt.auditLog = failingIdleAudit{orig}
	if _, err := rt.sweepIdlePreview(ctx, p, time.Now()); err == nil || previewIdlePending(p.ID) {
		t.Fatalf("audit failure: err=%v pending=%v", err, previewIdlePending(p.ID))
	}
	rt.auditLog = orig

	if removed, err := rt.sweepIdlePreview(ctx, p, time.Now()); err != nil || removed || !previewIdlePending(p.ID) {
		t.Fatalf("notice: removed=%v err=%v pending=%v", removed, err, previewIdlePending(p.ID))
	}

	// A deploy after the listing makes the snapshot stale: skip and forget.
	cur, _ := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	cur.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.UpdatePreviewEnvironment(ctx, *cur); err != nil {
		t.Fatal(err)
	}
	if removed, err := rt.sweepIdlePreview(ctx, p, time.Now().Add(2*time.Hour)); err != nil || removed || previewIdlePending(p.ID) {
		t.Fatalf("stale snapshot: removed=%v err=%v pending=%v", removed, err, previewIdlePending(p.ID))
	}
	if _, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42); err != nil {
		t.Fatalf("preview must survive: %v", err)
	}

	// Unchanged snapshot, notice older than grace: removed.
	cur.UpdatedAt = p.UpdatedAt
	if err := db.UpdatePreviewEnvironment(ctx, *cur); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.sweepIdlePreview(ctx, *cur, time.Now()); err != nil {
		t.Fatal(err)
	}
	if removed, err := rt.sweepIdlePreview(ctx, *cur, time.Now().Add(2*time.Hour)); err != nil || !removed {
		t.Fatalf("delete after grace: removed=%v err=%v", removed, err)
	}
}
