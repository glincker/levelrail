package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestListHubSessionsKeepsItemsPerSession(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	want := map[string]int{"s1": 2, "s2": 1, "s3": 0}
	for id, n := range want {
		var items []store.MigrationItem
		for i := range n {
			name := id + string(rune('a'+i))
			items = append(items, store.MigrationItem{SessionID: id, SourceDB: name, TargetName: name, Selected: true})
		}
		if err := db.CreateMigrationSession(t.Context(), store.MigrationSession{ID: id, Engine: "postgres", CreatedAt: time.Now()}, items); err != nil {
			t.Fatal(err)
		}
	}
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/migration/hub/sessions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body)
	}
	var out []hubSessionResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != len(want) {
		t.Fatalf("sessions = %d, want %d", len(out), len(want))
	}
	for _, s := range out {
		if s.Summary.Databases != want[s.ID] {
			t.Errorf("%s databases = %d, want %d", s.ID, s.Summary.Databases, want[s.ID])
		}
		if len(s.Items) != 0 {
			t.Errorf("%s list carries items", s.ID)
		}
	}
}
