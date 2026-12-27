package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/store"
)

// deleteDuring runs save while a delete holds the name lock, then removes the row and lets save go on.
func deleteDuring(t *testing.T, db *store.DB, name string, save func()) {
	t.Helper()
	unlock := lockAppName(name)
	done := make(chan struct{})
	go func() {
		defer close(done)
		save()
	}()
	// A save that does not wait for the lock finishes inside this window and recreates or outruns the row.
	select {
	case <-done:
		t.Error("save did not wait for the delete holding the name")
	case <-time.After(300 * time.Millisecond):
	}
	err := db.DeleteDesiredDatabase(context.Background(), name)
	unlock()
	<-done
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := db.GetDesiredDatabase(context.Background(), name); !errors.Is(err, store.ErrDatabaseNotFound) {
		t.Fatalf("database after delete: err = %v, want not found", err)
	}
}

func TestDatabaseSaveDeleteKeepsItDeleted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, path, body string }{
		{"savedel-limits", "/resources", `{"resources":{"memory_bytes":536870912}}`},
		{"savedel-version", "/version", `{"version":"7.4"}`},
		{"savedel-pending", "/pending-settings", `{"version":"7","resources":{"memory_bytes":536870912}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			mustCreateDatabase(t, rt, cookie, `{"name":"`+c.name+`","engine":"redis","version":"7"}`)
			dbprovision.NewRecorder(db).Open(context.Background(), c.name).Fail(dbprovision.StepCreateVolume, errors.New("pull failed"))
			var rec *httptest.ResponseRecorder
			req := authedRequest(t, cookie, http.MethodPut, "/api/v1/databases/"+c.name+c.path, c.body)
			deleteDuring(t, db, c.name, func() {
				rec = httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, req)
			})
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d body=%s, want 404", rec.Code, rec.Body.String())
			}
		})
	}

	t.Run("advisor", func(t *testing.T) {
		t.Parallel()
		const name = "savedel-advisor"
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		mustCreateDatabase(t, rt, cookie, `{"name":"`+name+`","engine":"redis","version":"7"}`)
		f := resourceadvisor.Finding{
			Resource: resourceadvisor.Ref{Kind: resourceadvisor.ResourceDatabase, Name: name},
			Action:   &resourceadvisor.Action{Type: resourceadvisor.ActionSetMemoryLimit, Value: 536870912},
		}
		req := authedRequest(t, cookie, http.MethodPost, "/", "")
		var err error
		deleteDuring(t, db, name, func() {
			err = rt.applyAdvisorToDatabase(req, f, &advisorApplyResponse{}, true)
		})
		if !errors.Is(err, store.ErrDatabaseNotFound) {
			t.Fatalf("apply error = %v, want database not found", err)
		}
	})
}
