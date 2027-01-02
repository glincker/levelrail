package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// userCache remembers user rows read during ONE request. It is made per
// request (never process wide), so a revoked or disabled user is seen on the
// very next request. Only successful reads are kept, never errors.
type userCache struct {
	mu    sync.Mutex
	users map[string]store.User
	// gen counts drops, so a read that raced a write is not stored.
	gen uint64
	// flight holds the reads in progress, so parallel sub requests share one lookup per user.
	flight map[string]*userCall
	// acts and open hold session activity rows and the users whose visibility is unrestricted; both follow gen.
	acts map[string]store.SessionActivity
	open map[string]struct{}
	// calls holds the in progress reads of those two kinds, keyed by kind and id.
	calls map[string]*memoCall
}

type memoCall struct {
	gen  uint64
	done chan struct{}
	val  any
	err  error
}

type userCall struct {
	gen  uint64
	done chan struct{}
	user *store.User
	err  error
}

type userCacheKey struct{}

// errSharedRead is what waiters see when the caller doing the shared read panicked.
var errSharedRead = errors.New("api: shared read did not finish")

// carryUserCache hands the parent's user rows to a replayed sub-request of the
// same caller (same headers, inside the parent's lifetime, read only parent);
// nothing user supplied can seed it, and each sub-request still authenticates itself.
func carryUserCache(ctx context.Context, parent *http.Request) context.Context {
	// ref: 012afd1a3b38
	if m := authMemoFrom(parent.Context()); m != nil && m.cache != nil && m.readOnly {
		return context.WithValue(ctx, userCacheKey{}, m.cache)
	}
	return ctx
}

// newAuthMemo builds the per request memo. Users are cached only for read methods,
// so a handler that mutates a user and re-reads it always hits the store.
func newAuthMemo(r *http.Request) *authMemo {
	m := &authMemo{readOnly: r.Method == http.MethodGet || r.Method == http.MethodHead}
	if !m.readOnly {
		return m
	}
	if c, ok := r.Context().Value(userCacheKey{}).(*userCache); ok {
		m.cache = c
	} else {
		m.cache = &userCache{users: map[string]store.User{}}
	}
	return m
}

func copyUser(u store.User) store.User {
	u.Abilities = slices.Clone(u.Abilities)
	if u.PasswordHash != nil {
		h := *u.PasswordHash
		u.PasswordHash = &h
	}
	if u.LastLoginAt != nil {
		t := *u.LastLoginAt
		u.LastLoginAt = &t
	}
	return u
}

func (m *userCache) get(id string) (*store.User, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return nil, false
	}
	c := copyUser(u)
	return &c, true
}

// load runs one lookup per user and generation; concurrent callers wait for it instead of repeating it.
// A call started before a drop is never joined after it, so a caller never sees a row older than a write it followed.
func (m *userCache) load(ctx context.Context, id string, read func(context.Context, string) (*store.User, error)) (*store.User, error) {
	m.mu.Lock()
	if c, ok := m.flight[id]; ok && c.gen == m.gen {
		m.mu.Unlock()
		select {
		case <-c.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if c.err != nil || c.user == nil {
			return c.user, c.err
		}
		u := copyUser(*c.user)
		return &u, nil
	}
	c := &userCall{gen: m.gen, done: make(chan struct{}), err: errSharedRead}
	if m.flight == nil {
		m.flight = map[string]*userCall{}
	}
	m.flight[id] = c
	m.mu.Unlock()
	// Deferred so a panicking read still releases the waiters.
	func() {
		defer func() {
			m.mu.Lock()
			if m.flight[id] == c {
				delete(m.flight, id)
			}
			m.mu.Unlock()
			close(c.done)
		}()
		c.user, c.err = read(ctx, id)
		m.mu.Lock()
		defer m.mu.Unlock()
		if c.err == nil && c.user != nil && m.gen == c.gen {
			m.users[c.user.ID] = copyUser(*c.user)
		}
	}()
	if c.err != nil || c.user == nil {
		return c.user, c.err
	}
	u := copyUser(*c.user)
	return &u, nil
}

func (m *userCache) forget(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, id)
	delete(m.open, id)
	m.gen++
}

// forgetSession drops one session's activity row after a write to it.
func (m *userCache) forgetSession(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.acts, id)
	m.gen++
}

// clear drops every row, for a write that cannot name the users it changed.
func (m *userCache) clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.users)
	clear(m.acts)
	clear(m.open)
	m.gen++
}

// memoAuthStore answers repeated GetUserByID calls of one request from the
// memo. With no memo in the context every call goes straight to the store.
type memoAuthStore struct {
	AuthStore
}

// Unwrap exposes the store for optional interface checks.
func (a *memoAuthStore) Unwrap() AuthStore { return a.AuthStore }

func (a *memoAuthStore) GetUserByID(ctx context.Context, id string) (*store.User, error) {
	m := userCacheFrom(ctx)
	if m == nil {
		return a.AuthStore.GetUserByID(ctx, id)
	}
	if u, ok := m.get(id); ok {
		return u, nil
	}
	return m.load(ctx, id, a.AuthStore.GetUserByID)
}

// Every write below drops the memo first and after, so a later read in the same request sees the new row.
func (a *memoAuthStore) CreateUser(ctx context.Context, u store.User) error {
	m := userCacheFrom(ctx)
	if m != nil {
		m.forget(u.ID)
		defer m.forget(u.ID)
	}
	return a.AuthStore.CreateUser(ctx, u)
}

func (a *memoAuthStore) ReplaceUserPassword(ctx context.Context, id string, checked *string, hash string) error {
	return a.write(ctx, id, func() error { return a.AuthStore.ReplaceUserPassword(ctx, id, checked, hash) })
}

func (a *memoAuthStore) UpdateUserLastLogin(ctx context.Context, id string, when time.Time) error {
	return a.write(ctx, id, func() error { return a.AuthStore.UpdateUserLastLogin(ctx, id, when) })
}

func (a *memoAuthStore) DeleteUser(ctx context.Context, id string) error {
	return a.write(ctx, id, func() error { return a.AuthStore.DeleteUser(ctx, id) })
}

func (a *memoAuthStore) UpdateUserAbilities(ctx context.Context, id string, abilities []string) error {
	return a.write(ctx, id, func() error { return a.AuthStore.UpdateUserAbilities(ctx, id, abilities) })
}

func (a *memoAuthStore) UpdateUserDisplayName(ctx context.Context, id, name string) error {
	return a.write(ctx, id, func() error { return a.AuthStore.UpdateUserDisplayName(ctx, id, name) })
}

func (a *memoAuthStore) SetUserSetupSession(ctx context.Context, userID, sessionID, ip string) error {
	return a.write(ctx, userID, func() error { return a.AuthStore.SetUserSetupSession(ctx, userID, sessionID, ip) })
}

func (a *memoAuthStore) ClaimFirstLoginTrust(ctx context.Context, userID string) (bool, error) {
	var claimed bool
	err := a.write(ctx, userID, func() (err error) {
		claimed, err = a.AuthStore.ClaimFirstLoginTrust(ctx, userID)
		return err
	})
	return claimed, err
}

func (a *memoAuthStore) write(ctx context.Context, id string, do func() error) error {
	m := userCacheFrom(ctx)
	if m != nil {
		m.forget(id)
		defer m.forget(id)
	}
	return do()
}

func userCacheFrom(ctx context.Context) *userCache {
	if m := authMemoFrom(ctx); m != nil {
		return m.cache
	}
	return nil
}

// memoRolesStore drops cached users around every role write that rewrites the
// users table, since those rows change outside rt.auth.
type memoRolesStore struct {
	RoleStore
}

func (a *memoRolesStore) around(ctx context.Context, id string, do func() error) error {
	m := userCacheFrom(ctx)
	if m == nil {
		return do()
	}
	drop := func() {
		if id == "" {
			m.clear()
			return
		}
		m.forget(id)
	}
	drop()
	defer drop()
	return do()
}

func (a *memoRolesStore) SetUserRole(ctx context.Context, userID, roleID string) error {
	return a.around(ctx, userID, func() error { return a.RoleStore.SetUserRole(ctx, userID, roleID) })
}

func (a *memoRolesStore) SyncRoleAbilities(ctx context.Context, roleID string) error {
	return a.around(ctx, "", func() error { return a.RoleStore.SyncRoleAbilities(ctx, roleID) })
}

func (a *memoRolesStore) UpdateRoleAndSync(ctx context.Context, r store.Role) error {
	return a.around(ctx, "", func() error { return a.RoleStore.UpdateRoleAndSync(ctx, r) })
}

func (a *memoRolesStore) UpdateRole(ctx context.Context, r store.Role) error {
	return a.around(ctx, "", func() error { return a.RoleStore.UpdateRole(ctx, r) })
}

func (a *memoRolesStore) DeleteRole(ctx context.Context, id string) error {
	return a.around(ctx, "", func() error { return a.RoleStore.DeleteRole(ctx, id) })
}

func (a *memoRolesStore) GrantTimedRole(ctx context.Context, userID, roleID, grantedBy string, expires, now time.Time) (store.RoleGrant, error) {
	var g store.RoleGrant
	err := a.around(ctx, userID, func() (err error) {
		g, err = a.RoleStore.GrantTimedRole(ctx, userID, roleID, grantedBy, expires, now)
		return err
	})
	return g, err
}

// RevertExpiredRoleGrants runs on every request, so it drops only when it ended a grant (or failed, which may
// leave the users table half changed); a no-op sweep must not wipe the shared rows.
func (a *memoRolesStore) RevertExpiredRoleGrants(ctx context.Context, userID string, now time.Time) ([]store.RoleGrant, error) {
	m := userCacheFrom(ctx)
	ended, err := a.RoleStore.RevertExpiredRoleGrants(ctx, userID, now)
	if m == nil || (err == nil && len(ended) == 0) {
		return ended, err
	}
	if err != nil && userID == "" {
		m.clear()
	}
	if userID != "" {
		m.forget(userID)
	}
	for _, g := range ended {
		m.forget(g.UserID)
	}
	return ended, err
}

// memoRead serves one cached kind from the per request cache. A read that raced a drop is not stored, parallel
// callers share one read, and a failed shared read is retried by each waiter so no caller inherits another's error.
func memoRead[T any](ctx context.Context, m *userCache, key string, get func() (T, bool), keep func(T) bool, put func(T), clone func(T) T, read func(context.Context) (T, error)) (T, error) {
	var zero T
	m.mu.Lock()
	if v, ok := get(); ok {
		m.mu.Unlock()
		return clone(v), nil
	}
	if w, ok := m.calls[key]; ok && w.gen == m.gen {
		m.mu.Unlock()
		select {
		case <-w.done:
		case <-ctx.Done():
			return zero, ctx.Err()
		}
		if w.err == nil {
			return clone(w.val.(T)), nil
		}
		// A failed shared read is never reused: read again.
		m.mu.Lock()
	}
	c := &memoCall{gen: m.gen, done: make(chan struct{}), err: errSharedRead}
	if m.calls == nil {
		m.calls = map[string]*memoCall{}
	}
	m.calls[key] = c
	m.mu.Unlock()
	// Deferred so a panicking read still releases the waiters, who then read again.
	defer func() {
		m.mu.Lock()
		if m.calls[key] == c {
			delete(m.calls, key)
		}
		m.mu.Unlock()
		close(c.done)
	}()
	v, err := read(ctx)
	func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err == nil && m.gen == c.gen && keep(v) {
			put(clone(v))
		}
	}()
	c.val, c.err = clone(v), err
	if err != nil {
		return zero, err
	}
	return v, nil
}

func keepValue[T any](v T) T { return v }

func cloneVisibility(v store.Visibility) store.Visibility {
	if v.EnvironmentIDs != nil {
		v.EnvironmentIDs = maps.Clone(v.EnvironmentIDs)
	}
	return v
}

// cachedUserVisibility reads a user's visibility once per request when the user is unrestricted. A restricted
// answer depends on environment grants written elsewhere, so it is always read fresh.
func cachedUserVisibility(ctx context.Context, db interface {
	UserVisibility(context.Context, string) (store.Visibility, error)
}, userID string) (store.Visibility, error) {
	m := userCacheFrom(ctx)
	if m == nil {
		return db.UserVisibility(ctx, userID)
	}
	return memoRead(ctx, m, "vis:"+userID,
		func() (store.Visibility, bool) { _, ok := m.open[userID]; return store.Visibility{}, ok },
		func(v store.Visibility) bool { return !v.Restricted },
		func(store.Visibility) {
			if m.open == nil {
				m.open = map[string]struct{}{}
			}
			m.open[userID] = struct{}{}
		},
		cloneVisibility,
		func(ctx context.Context) (store.Visibility, error) { return db.UserVisibility(ctx, userID) })
}

// memoAccessPolicyStore answers repeated GetSessionActivity calls of one request from the memo and drops the row
// around every write to it. Session policies are read fresh: their team membership writers are too spread to wrap.
type memoAccessPolicyStore struct {
	AccessPolicyStore
}

func (a *memoAccessPolicyStore) GetSessionActivity(ctx context.Context, sessionID string) (store.SessionActivity, error) {
	m := userCacheFrom(ctx)
	if m == nil {
		return a.AccessPolicyStore.GetSessionActivity(ctx, sessionID)
	}
	return memoRead(ctx, m, "act:"+sessionID,
		func() (store.SessionActivity, bool) { v, ok := m.acts[sessionID]; return v, ok },
		func(store.SessionActivity) bool { return true },
		func(v store.SessionActivity) {
			if m.acts == nil {
				m.acts = map[string]store.SessionActivity{}
			}
			m.acts[sessionID] = v
		},
		keepValue[store.SessionActivity],
		func(ctx context.Context) (store.SessionActivity, error) {
			return a.AccessPolicyStore.GetSessionActivity(ctx, sessionID)
		})
}

func (a *memoAccessPolicyStore) TouchSessionActivity(ctx context.Context, sessionID, userID string, now time.Time) error {
	return a.writeSession(ctx, sessionID, func() error { return a.AccessPolicyStore.TouchSessionActivity(ctx, sessionID, userID, now) })
}

func (a *memoAccessPolicyStore) SetSessionMethod(ctx context.Context, sessionID, userID, method string, now time.Time) error {
	return a.writeSession(ctx, sessionID, func() error {
		return a.AccessPolicyStore.SetSessionMethod(ctx, sessionID, userID, method, now)
	})
}

func (a *memoAccessPolicyStore) SetSessionRemembered(ctx context.Context, sessionID, userID string, now time.Time) error {
	return a.writeSession(ctx, sessionID, func() error { return a.AccessPolicyStore.SetSessionRemembered(ctx, sessionID, userID, now) })
}

func (a *memoAccessPolicyStore) ClearSessionRemembered(ctx context.Context, sessionID string) error {
	return a.writeSession(ctx, sessionID, func() error { return a.AccessPolicyStore.ClearSessionRemembered(ctx, sessionID) })
}

func (a *memoAccessPolicyStore) writeSession(ctx context.Context, sessionID string, do func() error) error {
	if m := userCacheFrom(ctx); m != nil {
		m.forgetSession(sessionID)
		defer m.forgetSession(sessionID)
	}
	return do()
}
