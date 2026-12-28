package rehydrate

import (
	"context"
	"testing"
	"time"
)

type fakeGate struct{ held, released []string }

func (g *fakeGate) Dependencies(context.Context) (map[string][]string, error) {
	return map[string][]string{"api": {"bad"}}, nil
}
func (g *fakeGate) Stopped(context.Context, string) (bool, error) { return false, nil }
func (g *fakeGate) Hold(_ context.Context, app string) error {
	g.held = append(g.held, app)
	return nil
}
func (g *fakeGate) Release(_ context.Context, app string) error {
	g.released = append(g.released, app)
	return nil
}

func TestServiceRun_AppStaysStoppedUntilItsDataIsIn(t *testing.T) {
	inv := testInventory()
	inv.dbs = []Database{{Name: "bad", Engine: "postgres"}}
	inv.backups = append(inv.backups, Backup{ID: "b9", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-time.Hour)})
	gate := &fakeGate{}
	svc := &Service{Inventory: inv, Restorer: &fakeRestorer{failFor: "bad"}, Apps: gate, Config: Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 1}, Now: func() time.Time { return testNow }}
	if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
		t.Fatal(err)
	}
	rep := waitSettled(t, svc)
	if len(gate.held) != 2 || len(gate.released) != 1 || gate.released[0] != "web" {
		t.Fatalf("held = %v released = %v, want api kept stopped", gate.held, gate.released)
	}
	if h := stillHeld(rep); len(h) != 1 || h[0].App != "api" || h[0].Reason != "waiting for database/bad" {
		t.Fatalf("still held = %+v", h)
	}

	// Skipping the failed row lets the app start.
	if _, err := svc.Start(context.Background(), PlanOptions{OnlyFailed: true, Skip: []string{"database/bad"}}); err != nil {
		t.Fatal(err)
	}
	if h := stillHeld(waitSettled(t, svc)); len(h) != 0 {
		t.Fatalf("still held after skip = %+v", h)
	}
}
