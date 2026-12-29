package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
)

func TestHandleSetDatabaseNode_RefusedWhileDatabaseHeld(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedDatabaseOnNode(t, db, "node_1")
	if err := db.UpdateDatabaseNode(context.Background(), "main", "node_1"); err != nil {
		t.Fatal(err)
	}
	put := func(body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/databases/main/node", body))
		return rec.Code
	}

	clearBusy, free := backup.TryMarkImport(backup.DatabaseBusyKey("main"))
	if !free {
		t.Fatal("database already marked busy")
	}
	defer clearBusy()
	if code := put(`{"node_id":""}`); code != http.StatusConflict {
		t.Errorf("busy: status = %d, want 409", code)
	}
	d, err := db.GetDesiredDatabase(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if d.NodeID != "node_1" {
		t.Errorf("stored NodeID = %q, want node_1", d.NodeID)
	}
	if code := put(`{"node_id":"node_1"}`); code != http.StatusOK {
		t.Errorf("unchanged node while busy: status = %d, want 200", code)
	}
}
