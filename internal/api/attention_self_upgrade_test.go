package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

func TestAttentionSelfUpgrade(t *testing.T) {
	rt, db := newTestRouter(t)
	WithSelfUpgrade(db, func(context.Context, []string) error { return nil })(rt)
	WithUpgradeHistory(db)(rt)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	admin := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, (*teamScope)(nil)))
	root := []string{AbilityRoot}
	ctx := context.Background()

	if got := rt.selfUpgradeAttentionItems(admin, root); got != nil {
		t.Fatalf("clean install: %+v", got)
	}
	back, _, err := db.InsertUpgradeHistory(ctx, store.UpgradeHistoryEntry{
		Kind: upgradehistory.KindRolledBack, FromVersion: "v1.1.0", ToVersion: "v1.0.0", OccurredAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rt.selfUpgradeAttentionItems(admin, root)
	if len(got) != 1 || got[0].Kind != attention.KindSelfUpgradeFailed || got[0].Subject != "v1.1.0" {
		t.Fatalf("unacked rollback: %+v", got)
	}
	if got := rt.selfUpgradeAttentionItems(admin, []string{AbilityRead}); got != nil {
		t.Fatalf("reader saw %+v", got)
	}
	if _, _, err := db.AcknowledgeUpgrade(ctx, back.ID, "user", "u1", "Root", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := rt.selfUpgradeAttentionItems(admin, root); got != nil {
		t.Fatalf("acked: %+v", got)
	}
	if err := db.UpsertSelfUpgradeAttempt(ctx, store.SelfUpgradeAttempt{
		ID: "a2", FromVersion: "v1.0.0", ToVersion: "v1.2.0", Outcome: selfupgrade.OutcomeFailed,
		FailedStep: selfupgrade.StepDownload, Error: "no route\nmore", StartedAt: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatal(err)
	}
	got = rt.selfUpgradeAttentionItems(admin, root)
	if len(got) != 1 || got[0].Params["attempt"] != "a2" || got[0].Params["reason"] != "no route" {
		t.Fatalf("failed attempt: %+v", got)
	}
}
