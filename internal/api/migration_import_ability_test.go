package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// These routes replace a database's contents, so they need the same ability as a database import.
func TestHostedImportAndCopyNeedRoot(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "main", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	token := seedMatrixToken(t, db, "sensitive", []string{AbilityWriteSensitive})
	for _, path := range []string{"/copy", "/hosted/preflight", "/hosted/run"} {
		if code := matrixDo(rt, http.MethodPost, "/api/v1/imports/platform/databases/main"+path, bearer(token)); code != http.StatusForbidden {
			t.Errorf("POST %s with write:sensitive = %d, want 403", path, code)
		}
	}
}
