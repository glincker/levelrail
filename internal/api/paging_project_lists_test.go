package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPagingProjectAndReleaseGroupListsDefaultCap(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rows := defaultListMaxLimit + 3
	for i := range rows {
		id := fmt.Sprintf("cap-%d", i)
		if err := db.SaveProject(t.Context(), store.Project{ID: id, Name: id}); err != nil {
			t.Fatalf("seed project: %v", err)
		}
		if err := db.SaveReleaseGroup(t.Context(), store.ReleaseGroup{Name: id, Apps: []string{"web"}}); err != nil {
			t.Fatalf("seed release group: %v", err)
		}
	}

	for _, path := range []string{"/api/v1/projects", "/api/v1/release-groups"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		var got []json.RawMessage
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("%s: status %d, decode: %v", path, rec.Code, err)
		}
		if len(got) != defaultListMaxLimit {
			t.Errorf("%s: default page = %d rows, want %d", path, len(got), defaultListMaxLimit)
		}
		if total, err := strconv.Atoi(rec.Header().Get("X-Total-Count")); err != nil || total < rows {
			t.Errorf("%s: X-Total-Count = %q, want at least %d", path, rec.Header().Get("X-Total-Count"), rows)
		}
	}
}
