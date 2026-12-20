package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type countingAuth struct {
	AuthStore
	gets    int
	failOne bool
}

func (c *countingAuth) GetUserByID(ctx context.Context, id string) (*store.User, error) {
	c.gets++
	if c.failOne {
		c.failOne = false
		return nil, errors.New("boom")
	}
	return c.AuthStore.GetUserByID(ctx, id)
}

func memoCtx(t *testing.T) context.Context {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	var ctx context.Context
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).ServeHTTP(httptest.NewRecorder(), r)
	return ctx
}

func TestAuthMemo_ReadsOnceAndSeesOwnWrites(t *testing.T) {
	_, db := newTestRouter(t)
	u := storeUserWithAbilitiesForTest(t, db, "memo@example.test", []string{AbilityRead})
	inner := &countingAuth{AuthStore: db}
	a := &memoAuthStore{AuthStore: inner}
	ctx := memoCtx(t)
	for range 3 {
		got, err := a.GetUserByID(ctx, u.ID)
		if err != nil || got.ID != u.ID {
			t.Fatalf("GetUserByID = %v, %v", got, err)
		}
	}
	if inner.gets != 1 {
		t.Fatalf("store reads = %d, want 1", inner.gets)
	}
	if err := a.UpdateUserAbilities(ctx, u.ID, []string{AbilityRoot}); err != nil {
		t.Fatal(err)
	}
	got, err := a.GetUserByID(ctx, u.ID)
	if err != nil || !hasAbility(got.Abilities, AbilityRoot) {
		t.Fatalf("read after write = %v, %v; want the new abilities", got, err)
	}
	got.Abilities[0] = "mutated"
	again, _ := a.GetUserByID(ctx, u.ID)
	if again.Abilities[0] == "mutated" {
		t.Fatal("memo handed out shared state")
	}
}

func TestAuthMemo_ErrorsAreNotCachedAndNoMemoReadsDirect(t *testing.T) {
	_, db := newTestRouter(t)
	u := storeUserForTest(t, db, "memo2@example.test")
	inner := &countingAuth{AuthStore: db, failOne: true}
	a := &memoAuthStore{AuthStore: inner}
	ctx := memoCtx(t)
	if _, err := a.GetUserByID(ctx, u.ID); err == nil {
		t.Fatal("want the lookup error")
	}
	if _, err := a.GetUserByID(ctx, u.ID); err != nil {
		t.Fatalf("second read = %v, want success (error must not be cached)", err)
	}
	if _, err := a.GetUserByID(ctx, "missing"); !errors.Is(err, store.ErrUserNotFound) {
		t.Fatalf("missing user err = %v", err)
	}
	if _, err := a.GetUserByID(ctx, "missing"); !errors.Is(err, store.ErrUserNotFound) || inner.gets != 4 {
		t.Fatalf("not found must not be cached: err=%v gets=%d", err, inner.gets)
	}
	plain := context.Background()
	before := inner.gets
	_, _ = a.GetUserByID(plain, u.ID)
	_, _ = a.GetUserByID(plain, u.ID)
	if inner.gets-before != 2 {
		t.Fatalf("no memo must read the store every time, got %d", inner.gets-before)
	}
}

func TestAuthMemo_MutatingRequestGetsNoUserCache(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	var ctx context.Context
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).ServeHTTP(httptest.NewRecorder(), r)
	if userCacheFrom(ctx) != nil {
		t.Fatal("a mutating request must not cache user rows")
	}
}

func TestAuthMemo_NextRequestSeesRevocationAndDisabledUser(t *testing.T) {
	rt, db := newTestRouter(t)
	u := storeUserWithAbilitiesForTest(t, db, "revoked@example.test", []string{AbilityRead})
	cookie := sessionCookieForTest(t, rt, u.ID)
	get := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps", ""))
		return rec.Code
	}
	if code := get(); code != http.StatusOK {
		t.Fatalf("before revoke status = %d", code)
	}
	if err := db.UpdateUserAbilities(context.Background(), u.ID, []string{}); err != nil {
		t.Fatal(err)
	}
	if code := get(); code != http.StatusForbidden {
		t.Fatalf("after revoke status = %d, want 403", code)
	}
	if err := db.DeleteUser(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if code := get(); code == http.StatusOK {
		t.Fatalf("deleted user still served, status = %d", code)
	}
}
