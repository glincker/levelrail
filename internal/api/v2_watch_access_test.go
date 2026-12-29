package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestV2WatchAccessIsResolvedForEachBatch(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	user, cookie := newDefaultTeamDeveloper(t, f)
	s := newV2Server(f.rt)
	r := authedRequest(t, cookie, http.MethodGet, "/api/v2/apps?watch=1", "")
	r = r.WithContext(context.WithValue(r.Context(), authMemoKey{}, newAuthMemo(r)))
	access, err := s.watchAccess(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	batch := func(op string, want map[string]bool) {
		t.Helper()
		if access, err = s.watchAccess(r, access); err != nil {
			t.Fatal(err)
		}
		for name, ok := range want {
			if got := access.canRead(name); got != ok {
				t.Errorf("%s %s: readable %v, want %v", op, name, got, ok)
			}
		}
	}

	for _, name := range []string{"d-new", "b-new"} {
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.UpdateServiceProject(ctx, "b-new", projB); err != nil {
		t.Fatal(err)
	}
	batch(store.ResourceOpAdded, map[string]bool{"d-new": true, "b-new": false, "no-owner": false})

	for _, name := range []string{"d-new", "b-new"} {
		if err := f.db.DeleteDesiredService(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	batch(store.ResourceOpModified, map[string]bool{appB: false})
	batch(store.ResourceOpDeleted, map[string]bool{"d-new": true, "b-new": false, "no-owner": false})
	access.deleted("d-new")
	if access.canRead("d-new") {
		t.Error("d-new is readable after its deletion was sent")
	}
	batch(store.ResourceOpAdded, map[string]bool{"d-new": false})

	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "d-late", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	attachTestPolicy(t, f.db, "deny-late", "Deny", AbilityRead, "app:d-late", store.PrincipalTypeUser, user.ID)
	batch(store.ResourceOpModified, map[string]bool{"d-late": false})
}

func TestV2WatchClosesWhenTheCallerCannotBeResolved(t *testing.T) {
	rt, db := newTestRouter(t)
	s := newV2Server(rt)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	from, err := db.CurrentResourceVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	st := v2Stream{w: rec, rc: http.NewResponseController(rec), to: time.Second}
	open := &v2WatchAccess{canRead: func(string) bool { return true }}
	s.streamApps(httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v2/apps?watch=1", nil), st, from, v2Selector{}, open)
	if ctx.Err() != nil {
		t.Fatal("the stream stayed open without a caller")
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("sent %q without a caller", rec.Body.String())
	}
}

func TestV2WatchCarriesTheEnvironmentOfGoneAppsOnly(t *testing.T) {
	f := newTeamFixture(t)
	s := newV2Server(f.rt)
	env := &store.EnvironmentRef{ID: envA}
	prev := &v2WatchAccess{scope: &resourceScope{appEnv: map[string]*store.EnvironmentRef{"gone": env, appA2: env}}}
	next := &v2WatchAccess{scope: &resourceScope{appEnv: map[string]*store.EnvironmentRef{}}}
	if err := s.carryGone(context.Background(), prev, next); err != nil {
		t.Fatal(err)
	}
	if next.scope.appEnv["gone"] != env || next.scope.appEnv[appA2] != nil {
		t.Fatalf("carried %v, want only the app that is gone", next.scope.appEnv)
	}
	next.deleted("gone")
	if len(next.scope.appEnv) != 0 || len(next.carried) != 0 {
		t.Fatalf("still carried after the deletion was sent: %v", next.scope.appEnv)
	}
}

func TestV2WatchJudgesEachChangeByItsProject(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	s := newV2Server(f.rt)
	other, err := f.rt.createLocalUserInTeam(ctx, "dev@team-b.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleDeveloper), teamB, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(cookie *http.Cookie, prev *v2WatchAccess) *v2WatchAccess {
		t.Helper()
		access, err := s.watchAccess(authedRequest(t, cookie, http.MethodGet, "/api/v2/apps?watch=1", ""), prev)
		if err != nil {
			t.Fatal(err)
		}
		return access
	}
	from, err := f.db.CurrentResourceVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	create := func(project string) {
		t.Helper()
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "shared", Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceProject(ctx, "shared", project); err != nil {
			t.Fatal(err)
		}
	}
	seen := func(access *v2WatchAccess) map[string]int {
		t.Helper()
		changes, err := f.db.ResourceChangesSince(ctx, store.ResourceKindApp, from, 100)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, c := range changes {
			if _, ok := s.appEvent(ctx, c, v2Selector{}, access); ok {
				got[c.Op]++
			}
		}
		return got
	}

	create(projA)
	mine := resolve(f.cookies[store.TeamRoleDeveloper], nil)
	if err := f.db.DeleteDesiredService(ctx, "shared"); err != nil {
		t.Fatal(err)
	}
	if got := seen(resolve(f.cookies[store.TeamRoleDeveloper], mine)); got[store.ResourceOpDeleted] != 1 {
		t.Errorf("owner of the deleted app got %v, want its deletion", got)
	}

	create(projB)
	got := seen(resolve(sessionCookieForTest(t, f.rt, other.ID), nil))
	if len(got) != 1 || got[store.ResourceOpModified] != 1 {
		t.Errorf("new owner of the name got %v, want only the change made in its project", got)
	}
}
