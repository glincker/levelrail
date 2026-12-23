package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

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

func memoBearerGet(rt *Router, token, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

// A GET with a token whose owner's timed grant just ended must lose the grant's abilities at once.
func TestAuthMemo_GetAfterGrantExpiryIsRefused(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "memogrant@example.com")
	cookie := sessionCookieForTest(t, rt, uid)
	rec := postJSON(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"t","abilities":["root"],"expires_in_days":30}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body)
	}
	var res createTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/archives/policy"
	if rec := memoBearerGet(rt, res.Token, path); rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
		t.Fatalf("token should hold root while the grant runs: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	if rec := memoBearerGet(rt, res.Token, path); rec.Code != http.StatusForbidden {
		t.Fatalf("GET after expiry = %d, want 403: %s", rec.Code, rec.Body)
	}
}

// The revert inside a bundle sub request must reach the parent's shared cache.
func TestAuthMemo_SubRequestRevertDropsSharedRow(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "memosub@example.com")
	parent := httptest.NewRequest(http.MethodGet, "/", nil)
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { parent = r })).ServeHTTP(httptest.NewRecorder(), parent)
	ctx := parent.Context()
	if u, err := rt.auth.GetUserByID(ctx, uid); err != nil || !hasAbility(u.Abilities, AbilityRoot) {
		t.Fatalf("primed row = %v, %v", u, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	subReq := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(carryUserCache(context.Background(), parent))
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { subReq = r })).ServeHTTP(httptest.NewRecorder(), subReq)
	subCtx := subReq.Context()
	if _, err := rt.roles.RevertExpiredRoleGrants(subCtx, uid, time.Now()); err != nil {
		t.Fatal(err)
	}
	if u, err := rt.auth.GetUserByID(ctx, uid); err != nil || hasAbility(u.Abilities, AbilityRoot) {
		t.Fatalf("parent still sees the expired grant: %v, %v", u, err)
	}
}

// applySSORole writes a role then reads the user in one GET.
func TestAuthMemo_RoleWriteThenReadSeesNewRole(t *testing.T) {
	rt, db := newTestRouter(t)
	enableAccessRoles(t)
	u := storeUserForTest(t, db, "memorole@example.com")
	other := storeUserWithAbilitiesForTest(t, db, "memoother@example.com", []string{AbilityRead})
	ctx := memoCtx(t)
	if err := rt.roles.SetUserRole(ctx, u.ID, "role_viewer"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.auth.GetUserByID(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.auth.GetUserByID(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if err := rt.roles.SetUserRole(ctx, u.ID, "role_admin"); err != nil {
		t.Fatal(err)
	}
	got, err := rt.auth.GetUserByID(ctx, u.ID)
	if err != nil || !hasAbility(got.Abilities, AbilityRoot) {
		t.Fatalf("read after SetUserRole = %v, %v; want the admin abilities", got, err)
	}
	// An unrelated user's row stays cached.
	if _, err := db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.auth.GetUserByID(ctx, other.ID); err != nil {
		t.Fatalf("unrelated cached row dropped: %v", err)
	}
}

// The clamp must see the revert it just triggered, even when the owner row was read earlier in the request.
func TestAuthMemo_ClampSeesRevertAfterEarlierRead(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "memoclamp@example.com")
	ctx := memoCtx(t)
	if _, err := rt.auth.GetUserByID(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	if got := rt.clampToOwnerAbilities(ctx, uid, []string{AbilityRoot, AbilityRead}); slices.Contains(got, AbilityRoot) {
		t.Fatalf("clamp kept an expired ability: %v", got)
	}
}

// A sweep that ends nothing runs on every request and must not wipe the shared rows.
func TestAuthMemo_NoopRevertKeepsCachedRows(t *testing.T) {
	rt, db := newTestRouter(t)
	u := storeUserForTest(t, db, "memonoop@example.com")
	ctx := memoCtx(t)
	if _, err := rt.auth.GetUserByID(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.roles.RevertExpiredRoleGrants(ctx, u.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.auth.GetUserByID(ctx, u.ID); err != nil {
		t.Fatalf("row dropped by a no-op sweep: %v", err)
	}
}

type countingVis struct {
	db    *store.DB
	reads int
}

func (c *countingVis) UserVisibility(ctx context.Context, id string) (store.Visibility, error) {
	c.reads++
	return c.db.UserVisibility(ctx, id)
}

type countingActivity struct {
	AccessPolicyStore
	reads   int
	touches int
	seen    time.Time
}

func (c *countingActivity) GetSessionActivity(context.Context, string) (store.SessionActivity, error) {
	c.reads++
	return store.SessionActivity{LastSeenAt: c.seen, Seen: true, Method: "m"}, nil
}

func (c *countingActivity) TouchSessionActivity(_ context.Context, _, _ string, now time.Time) error {
	c.touches++
	c.seen = now
	return nil
}

func memoCtxMethod(t *testing.T, method string, parent *http.Request) context.Context {
	t.Helper()
	r := httptest.NewRequest(method, "/", nil)
	if parent != nil {
		r = r.WithContext(carryUserCache(context.Background(), parent))
	}
	var ctx context.Context
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).ServeHTTP(httptest.NewRecorder(), r)
	return ctx
}

func memoParent(t *testing.T) (*http.Request, context.Context) {
	t.Helper()
	parent := httptest.NewRequest(http.MethodGet, "/", nil)
	authMemoMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { parent = r })).ServeHTTP(httptest.NewRecorder(), parent)
	return parent, parent.Context()
}

func TestAuthMemo_VisibilityReadOnceAndDroppedByRoleWrites(t *testing.T) {
	rt, db := newTestRouter(t)
	enableAccessRoles(t)
	u := storeUserForTest(t, db, "memovis@example.com")
	vis := &countingVis{db: db}
	parent, ctx := memoParent(t)
	for range 3 {
		if v, err := cachedUserVisibility(ctx, vis, u.ID); err != nil || v.Restricted {
			t.Fatalf("visibility = %v, %v", v, err)
		}
	}
	if vis.reads != 1 {
		t.Fatalf("store reads = %d, want 1", vis.reads)
	}
	// A sibling sub request shares the cache and its write is seen by the parent.
	sub := memoCtxMethod(t, http.MethodGet, parent)
	if _, err := cachedUserVisibility(sub, vis, u.ID); err != nil || vis.reads != 1 {
		t.Fatalf("sibling read: err=%v reads=%d, want a shared hit", err, vis.reads)
	}
	if err := rt.roles.SetUserRole(sub, u.ID, "role_viewer"); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedUserVisibility(ctx, vis, u.ID); err != nil || vis.reads != 2 {
		t.Fatalf("read after role write: err=%v reads=%d, want a fresh read", err, vis.reads)
	}
	if err := rt.roles.UpdateRole(ctx, store.Role{ID: "role_viewer"}); err == nil {
		t.Log("role updated")
	}
	if _, err := cachedUserVisibility(ctx, vis, u.ID); err != nil || vis.reads != 3 {
		t.Fatalf("read after role update: reads=%d, want 3", vis.reads)
	}
	for range 2 {
		if _, err := cachedUserVisibility(memoCtxMethod(t, http.MethodPost, nil), vis, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	if vis.reads != 5 {
		t.Fatalf("POST reads = %d, want every read to hit the store", vis.reads)
	}
	if _, err := cachedUserVisibility(ctx, vis, "missing"); !errors.Is(err, store.ErrUserNotFound) {
		t.Fatalf("missing user err = %v", err)
	}
	if _, err := cachedUserVisibility(ctx, vis, "missing"); !errors.Is(err, store.ErrUserNotFound) || vis.reads != 7 {
		t.Fatalf("an error must not be cached: err=%v reads=%d", err, vis.reads)
	}
}

func TestAuthMemo_SessionActivityReadOnceAndDroppedByTouch(t *testing.T) {
	inner := &countingActivity{seen: time.Unix(100, 0)}
	a := &memoAccessPolicyStore{AccessPolicyStore: inner}
	parent, ctx := memoParent(t)
	for range 3 {
		if act, err := a.GetSessionActivity(ctx, "s1"); err != nil || !act.Seen {
			t.Fatalf("activity = %v, %v", act, err)
		}
	}
	if inner.reads != 1 {
		t.Fatalf("store reads = %d, want 1", inner.reads)
	}
	sub := memoCtxMethod(t, http.MethodGet, parent)
	if _, err := a.GetSessionActivity(sub, "s1"); err != nil || inner.reads != 1 {
		t.Fatalf("sibling read: err=%v reads=%d, want a shared hit", err, inner.reads)
	}
	if _, err := a.GetSessionActivity(ctx, "s2"); err != nil || inner.reads != 2 {
		t.Fatalf("another session must read the store: reads=%d", inner.reads)
	}
	now := time.Unix(500, 0)
	if err := a.TouchSessionActivity(sub, "s1", "u1", now); err != nil {
		t.Fatal(err)
	}
	act, err := a.GetSessionActivity(ctx, "s1")
	if err != nil || !act.LastSeenAt.Equal(now) || inner.reads != 3 {
		t.Fatalf("read after touch = %v, %v reads=%d; want the new last seen", act, err, inner.reads)
	}
	post := memoCtxMethod(t, http.MethodPost, nil)
	before := inner.reads
	_, _ = a.GetSessionActivity(post, "s1")
	_, _ = a.GetSessionActivity(post, "s1")
	if inner.reads-before != 2 {
		t.Fatalf("POST reads = %d, want 2", inner.reads-before)
	}
}
