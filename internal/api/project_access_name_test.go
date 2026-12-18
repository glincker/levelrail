package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestProjectAccessNameUsesProjectID(t *testing.T) {
	rt, db := newTestRouter(t)
	seedExportProject(t, db, false)
	tok := seedMatrixToken(t, db, "namer", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	do := func(method, path string) int { return matrixDo(rt, method, path, bearer(tok)) }

	// (c) unknown name looks like any other missing project.
	if got := do(http.MethodGet, "/api/v1/projects/nope/export"); got != http.StatusNotFound {
		t.Fatalf("unknown name = %d, want 404", got)
	}
	if got := do(http.MethodGet, "/api/v1/projects/proj_x/export"); got != http.StatusOK {
		t.Fatalf("baseline export = %d", got)
	}
	// (b) an allow written on the id covers a call made by name.
	attachTestPolicy(t, db, "proj-allow", "Allow", "*", "project:proj_x", store.PrincipalTypeToken, "namer")
	if got := do(http.MethodGet, "/api/v1/projects/proj_x/export"); got == http.StatusNotFound || got == http.StatusForbidden {
		t.Fatalf("allow on id = %d", got)
	}
	if got := do(http.MethodGet, "/api/v1/projects/shop/export"); got == http.StatusNotFound || got == http.StatusForbidden {
		t.Fatalf("allow on id via name = %d", got)
	}
	// (a) a deny written on the id blocks both routes by name and by id.
	attachTestPolicy(t, db, "proj-deny", "Deny", "*", "project:proj_x", store.PrincipalTypeToken, "namer")
	for _, path := range []string{"/api/v1/projects/shop/export", "/api/v1/projects/proj_x/export"} {
		if got := do(http.MethodGet, path); got != http.StatusNotFound {
			t.Fatalf("export %s = %d, want 404", path, got)
		}
	}
	for _, path := range []string{"/api/v1/projects/shop/clone", "/api/v1/projects/proj_x/clone"} {
		if got := do(http.MethodPost, path); got != http.StatusNotFound {
			t.Fatalf("clone %s = %d, want 404", path, got)
		}
	}
}
