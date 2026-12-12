package store

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spendcap"
)

func TestSpendOverrideEndsOnModeChangeClearAndRevoke(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	save := func(mode string) {
		t.Helper()
		cp := spendcap.Cap{App: "web", MonthlyCostCeiling: 5, Action: spendcap.ActionNone, GuardMode: mode}.Normalize()
		if err := db.SaveSpendCap(ctx, cp, spendcap.Event{App: "web", Period: spendcap.Period(now), Kind: spendcap.EventConfigured, At: now}, now); err != nil {
			t.Fatal(err)
		}
	}
	override := func() {
		t.Helper()
		o, err := spendcap.NewOverride("web", "hotfix", "root", now, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.SaveSpendOverride(ctx, o, spendcap.Event{App: "web", Period: o.Period, Kind: spendcap.EventOverride, At: now}); err != nil {
			t.Fatal(err)
		}
	}
	active := func() bool {
		t.Helper()
		_, ok, err := db.ActiveSpendOverride(ctx, "web", now)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	save(spendcap.GuardAlert)
	override()
	save(spendcap.GuardAlert)
	if !active() {
		t.Fatal("a save without a mode change must keep the override")
	}
	save(spendcap.GuardBlockDeploys)
	if active() {
		t.Fatal("a mode change must drop the override")
	}

	override()
	n, err := db.RevokeSpendOverrides(ctx, "web", spendcap.Event{App: "web", Period: spendcap.Period(now), Kind: spendcap.EventCleared, At: now})
	if err != nil || n != 1 || active() {
		t.Fatalf("revoke n=%d err=%v active=%v", n, err, active())
	}
	if n, _ := db.RevokeSpendOverrides(ctx, "web", spendcap.Event{App: "web", Kind: spendcap.EventCleared, At: now}); n != 0 {
		t.Fatalf("second revoke removed %d", n)
	}

	override()
	if err := db.DeleteSpendCap(ctx, "web", spendcap.Event{App: "web", Period: spendcap.Period(now), Kind: spendcap.EventCleared, At: now}); err != nil {
		t.Fatal(err)
	}
	if active() {
		t.Fatal("budget clear must drop the override")
	}
}
