package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type fixedWALShip struct{ st backup.WALShipStatus }

func (f *fixedWALShip) WALShipStatus(string) (backup.WALShipStatus, bool) { return f.st, true }

func TestWALShipAttention_RaiseAndClear(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabasePITR(ctx, "main", true, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ship := &fixedWALShip{st: backup.WALShipStatus{LastError: `put "https://s3.example/T0/sekrit": denied`, FailingSince: now.Add(-time.Minute)}}
	rt.SetWALShipStatus(ship)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.walShipAttentionItems(req, []string{AbilityRoot}, now); len(got) != 0 {
		t.Fatalf("inside the grace = %+v", got)
	}
	ship.st.FailingSince = now.Add(-time.Hour)
	items := rt.walShipAttentionItems(req, []string{AbilityRoot}, now)
	if len(items) != 1 || items[0].Subject != "main" || !strings.Contains(items[0].Action, "pitr status") || strings.Contains(items[0].Detail, "sekrit") {
		t.Fatalf("items = %+v", items)
	}
	ship.st = backup.WALShipStatus{LastSuccessAt: now}
	if got := rt.walShipAttentionItems(req, []string{AbilityRoot}, now); len(got) != 0 {
		t.Fatalf("after a success = %+v", got)
	}
}
