package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/store"
)

// A hidden database must not be told apart from a visible one by status, and its name collision
// must not confirm that it exists.
func TestDatabaseCreate_HiddenNameConflictIsGeneric(t *testing.T) {
	rt, _, cookie := scopedBulkFixture(t)
	create := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases", `{"name":"`+name+`","engine":"postgres","version":"16"}`))
		return rec
	}
	visible, hidden := create("open-db"), create("hidden-db")
	if visible.Code != http.StatusConflict || hidden.Code != http.StatusConflict {
		t.Fatalf("status visible=%d hidden=%d, want both 409; bodies %s / %s", visible.Code, hidden.Code, visible.Body.String(), hidden.Body.String())
	}
	if !strings.Contains(visible.Body.String(), "already exists") {
		t.Errorf("visible collision lost its helpful message: %s", visible.Body.String())
	}
	if strings.Contains(hidden.Body.String(), "exists") || !strings.Contains(hidden.Body.String(), msgNameUnavailable) {
		t.Errorf("hidden collision body = %s, want the generic message", hidden.Body.String())
	}
}

func TestDatabaseCreate_HiddenReservedBranchNameIsGeneric(t *testing.T) {
	rt, _, cookie := scopedBulkFixture(t)
	create := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases", `{"name":"`+name+`","engine":"postgres","version":"16"}`))
		return rec
	}
	visible, hidden := create("open-db-pr-1"), create("hidden-db-pr-1")
	if visible.Code != http.StatusConflict || hidden.Code != http.StatusConflict {
		t.Fatalf("status visible=%d hidden=%d, want both 409; %s / %s", visible.Code, hidden.Code, visible.Body.String(), hidden.Body.String())
	}
	if !strings.Contains(visible.Body.String(), "open-db") || strings.Contains(hidden.Body.String(), "hidden-db") {
		t.Errorf("bodies leak or lose the base name: %s / %s", visible.Body.String(), hidden.Body.String())
	}
}

func TestDatabaseImportAndRestore_HiddenCollisionIsGeneric(t *testing.T) {
	rt, _, _ := scopedBulkFixture(t)
	canSee := func(n string) bool { return n == "open-db" }
	a := &importApplier{rt: rt, canSee: canSee}
	for name, want := range map[string]string{"open-db": "already exists", "hidden-db": msgNameUnavailable} {
		_, err := a.CreateDatabase(t.Context(), platformimport.DatabasePlan{Name: name, Engine: "postgres", Version: "16"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("import %s: err = %v, want %q", name, err, want)
		}
	}
	err := rt.restoreDeletedDatabase(t.Context(), store.RecentlyDeleted{Name: "hidden-db", Snapshot: "{}"}, canSee)
	var conflict interface{ Error() string }
	if !errors.As(err, &conflict) || err == nil || strings.Contains(err.Error(), "exists again") {
		t.Errorf("restore hidden: err = %v, want generic", err)
	}
}
