package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusPage_LaterNoteKeepsResolvedAt(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	at := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	inc := store.StatusIncident{ID: "res1", Kind: statuspage.IncidentKind, Title: "Public", Status: statuspage.StatusResolved,
		Impact: "minor", StartsAt: at.Add(-time.Hour), ResolvedAt: &at}
	if err := db.SaveStatusIncident(context.Background(), inc); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/incidents/res1/updates", `{"status":"resolved","body":"Root cause"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("post update = %d %s", rec.Code, rec.Body)
	}
	got, err := db.GetStatusIncident(context.Background(), "res1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ResolvedAt == nil || !got.ResolvedAt.Equal(at) {
		t.Errorf("resolved_at = %v, want %v", got.ResolvedAt, at)
	}
}
