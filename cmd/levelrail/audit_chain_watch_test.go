package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// A tampered row raises the alert and names its sequence; repairing the row resolves it.
func TestAuditChainWatcherRaisesAndResolves(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "lr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for i := 0; i < 4; i++ {
		id, _ := store.NewAuditEntryID()
		e := store.AuditEntry{ID: id, ActorType: "system", ActorID: "t", ActorName: "t", Ability: "write", Method: "SYSTEM", Path: "p", StatusCode: 200, CreatedAt: store.FormatAuditTime(time.Now()), Action: "test.row"}
		if err := db.SaveAuditEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	w := &auditChainWatcher{db: db, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), interval: func(context.Context) time.Duration { return time.Minute }}
	rule := alerting.Rule{ID: "r", Kind: alerting.KindAuditChainBroken}
	eval := func() (alerting.Rule, string) {
		w.verify(ctx, time.Now())
		next, notice, err := alerting.EvaluateAuditChainBroken(ctx, w, rule, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return next, notice
	}
	if next, _ := eval(); next.Firing {
		t.Fatal("clean chain fired")
	}
	var orig string
	if err := db.QueryRowContext(ctx, `SELECT path FROM audit_log WHERE chain_seq = 2`).Scan(&orig); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE audit_log SET path = 'tampered' WHERE chain_seq = 2`); err != nil {
		t.Fatal(err)
	}
	next, notice := eval()
	if !next.Firing || notice == "" {
		t.Fatalf("tampered chain did not fire: %+v %q", next, notice)
	}
	rule = next
	if _, err := db.ExecContext(ctx, `UPDATE audit_log SET path = ? WHERE chain_seq = 2`, orig); err != nil {
		t.Fatal(err)
	}
	if next, _ := eval(); next.Firing {
		t.Fatal("repaired chain still fires")
	}
}
