package api

import (
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCloneApp_CopyData(t *testing.T) {
	const target, body = "/api/v1/apps/web/clone", `{"new_name":"web2","copy_data":true}`
	src := store.ServiceVolumeName("web", "data")
	dst := store.ServiceVolumeName("web2", "data")

	t.Run("copies read only and starts the clone", func(t *testing.T) {
		f := &transferRuntime{exported: gzTar(t, "a.txt", "hello")}
		rt, db, cookie := transferRouter(t, f)
		if rec := do(t, rt, cookie, http.MethodPost, target, body); rec.Code != http.StatusCreated {
			t.Fatalf("clone = %d %s", rec.Code, rec.Body.String())
		}
		for _, m := range f.mounts {
			if (m.Name == src) != m.ReadOnly || (m.Name != src && m.Name != dst) {
				t.Fatalf("source must be read only, writes only to the clone: %+v", f.mounts)
			}
		}
		if len(f.mounts) != 2 || len(f.extracted) == 0 {
			t.Fatalf("mounts = %+v extracted = %d", f.mounts, len(f.extracted))
		}
		got, err := db.GetDesiredService(t.Context(), "web2")
		if err != nil || got.Suspended {
			t.Fatalf("clone = %+v, %v; want started", got, err)
		}
	})

	t.Run("failed export leaves it stopped and unwritten", func(t *testing.T) {
		f := &transferRuntime{exported: gzTar(t, "a.txt", "hello"), exportErr: errors.New("tar exited 1")}
		rt, db, cookie := transferRouter(t, f)
		if rec := do(t, rt, cookie, http.MethodPost, target, body); rec.Code < http.StatusBadRequest {
			t.Fatalf("clone = %d %s", rec.Code, rec.Body.String())
		}
		got, err := db.GetDesiredService(t.Context(), "web2")
		if err != nil || !got.Suspended {
			t.Fatalf("clone = %+v, %v; want stopped", got, err)
		}
		if len(f.extracted) != 0 {
			t.Fatal("a failed export must not be written")
		}
	})

	t.Run("needs write:sensitive", func(t *testing.T) {
		f := &transferRuntime{}
		rt, db, _ := transferRouter(t, f)
		user := storeUserWithAbilitiesForTest(t, db, "w@example.com", []string{AbilityRead, AbilityWrite})
		cookie := sessionCookieForTest(t, rt, user.ID)
		if rec := do(t, rt, cookie, http.MethodPost, target, body); rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if _, err := db.GetDesiredService(t.Context(), "web2"); err == nil || len(f.mounts) != 0 {
			t.Fatal("a refused copy must create and mount nothing")
		}
	})
}
