package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusPage_DeleteIncidentOnlyPublished(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	seedInternalIncident(t, db, "intdel1")
	pub := store.StatusIncident{ID: "pubdel1", Kind: statuspage.IncidentKind, Title: "Public", Status: "investigating", Impact: "minor", StartsAt: time.Now().UTC()}
	if err := db.SaveStatusIncident(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/status-page/incidents/intdel1", ""); rec.Code != http.StatusNotFound {
		t.Errorf("delete unpublished = %d, want 404", rec.Code)
	}
	if _, err := db.GetInternalStatusIncident(context.Background(), "intdel1"); err != nil {
		t.Errorf("unpublished incident gone: %v", err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/status-page/incidents/pubdel1", ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete published = %d %s", rec.Code, rec.Body)
	}
}
