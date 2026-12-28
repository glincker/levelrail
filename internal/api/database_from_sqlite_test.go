package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeContainerList struct {
	states []docker.ContainerState
	err    error
}

func (f fakeContainerList) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return f.states, f.err
}

func TestSqliteSwitchNeedsAStoppedUngatedApp(t *testing.T) {
	ctx := context.Background()
	link := store.DatabaseEnvRef{Database: "pg", Field: "url"}
	for name, tc := range map[string]struct {
		running bool
		list    fakeContainerList
		setup   func(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie)
		want    string
	}{
		"stopped": {},
		"running": {running: true, want: "stop the app first"},
		"unknown": {list: fakeContainerList{err: errors.New("down")}, want: "could not be checked"},
		"protected environment": {setup: func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			seedProtectedDeployFixture(t, db)
		}, want: "need an approval"},
		"freeze": {setup: func(t *testing.T, rt *Router, _ *store.DB, cookie *http.Cookie) {
			if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen()); rec.Code != http.StatusOK {
				t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
			}
		}, want: "deploy freeze"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newSafetyRouter(t, nil)
			rt.containers = tc.list
			if tc.setup != nil {
				tc.setup(t, rt, db, cookie)
			}
			if err := db.UpdateServiceSuspended(ctx, "web", !tc.running); err != nil {
				t.Fatal(err)
			}
			got := rt.sqliteSwitchRefusal(ctx, "web", "DATABASE_URL", link, false)
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Fatalf("refusal = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSqliteUndoHonorsDeployFreeze(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, nil)
	rt.execRuntime = func(string) (docker.Runtime, error) { return nil, errors.New("must not run") }
	if err := db.SaveAppSqliteMove(context.Background(), store.AppSqliteMove{App: "web", Volume: "data", Path: "app.db",
		Database: "pg", EnvVar: "DATABASE_URL", Phase: sqliteMoveSwitched}); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen()); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/sqlite-move/undo", `{"confirm":"web"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "deploy freeze") {
		t.Fatalf("undo during freeze = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSqliteSwitchAfterUndoNeedsARehearsal(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, nil)
	rt.execRuntime = func(string) (docker.Runtime, error) { return nil, errors.New("must not run") }
	if err := db.SaveAppSqliteMove(context.Background(), store.AppSqliteMove{App: "web", Volume: "data", Path: "app.db",
		Database: "pg", Phase: sqliteMoveUndone, Tables: []string{"users"}}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/sqlite-move/switch", `{"confirm":"web"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "rehearsal") {
		t.Fatalf("switch after undo = %d %s", rec.Code, rec.Body.String())
	}
}
