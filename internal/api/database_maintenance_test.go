package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestMaintenanceRefusesSecondRunAndUnconfirmedFull(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/maintenance", `{"schema":"public","table":"orders","action":"vacuum_full"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("full without confirm = %d %s", rec.Code, rec.Body.String())
	}

	m := store.MaintenanceRun{ID: "a", Database: "main", Schema: "public", Table: "orders", Action: "analyze", StartedAt: time.Now()}
	if err := db.StartMaintenanceRun(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	m.ID = "b"
	if err := db.StartMaintenanceRun(context.Background(), m); !errors.Is(err, store.ErrMaintenanceBusy) {
		t.Fatalf("second run err = %v", err)
	}
}
