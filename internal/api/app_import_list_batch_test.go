package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestListAppImportSessionsKeepsItemsPerSession(t *testing.T) {
	h := newAppImportHarness(t)
	want := map[string]int{"s1": 2, "s2": 1, "s3": 0}
	for id, n := range want {
		var items []store.AppImportItem
		for i := range n {
			name := id + string(rune('a'+i))
			items = append(items, store.AppImportItem{SessionID: id, SourceID: name, SourceName: name, State: store.AppImportPlanned})
		}
		if err := h.db.CreateAppImportSession(t.Context(), store.AppImportSession{ID: id, CreatedAt: time.Now()}, items); err != nil {
			t.Fatal(err)
		}
	}
	rec := h.call(http.MethodGet, "/api/v1/migration/apps/sessions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body)
	}
	var out struct {
		Sessions []appImportSessionResource `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Sessions) != len(want) {
		t.Fatalf("sessions = %d, want %d", len(out.Sessions), len(want))
	}
	for _, s := range out.Sessions {
		if got := s.States[store.AppImportPlanned]; got != want[s.ID] {
			t.Errorf("%s planned = %d, want %d", s.ID, got, want[s.ID])
		}
		if len(s.Items) != 0 {
			t.Errorf("%s list carries items", s.ID)
		}
	}
}
