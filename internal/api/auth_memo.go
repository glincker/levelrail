package api

import (
	"context"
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
}

type userCacheKey struct{}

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

func (m *userCache) generation() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

func (m *userCache) put(u *store.User, gen uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != gen {
		return
	}
	m.users[u.ID] = copyUser(*u)
}

func (m *userCache) forget(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, id)
	m.gen++
}

// clear drops every row, for a write that cannot name the users it changed.
func (m *userCache) clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.users)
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
	gen := m.generation()
	u, err := a.AuthStore.GetUserByID(ctx, id)
	if err != nil || u == nil {
		return u, err
	}
	m.put(u, gen)
	return u, nil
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

func (a *memoAuthStore) UpdateUserPasswordHash(ctx context.Context, id string, hash *string) error {
	return a.write(ctx, id, func() error { return a.AuthStore.UpdateUserPasswordHash(ctx, id, hash) })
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

// RevertExpiredRoleGrants may end grants for users other than userID when it is empty, so it drops by the grants it ended.
func (a *memoRolesStore) RevertExpiredRoleGrants(ctx context.Context, userID string, now time.Time) ([]store.RoleGrant, error) {
	m := userCacheFrom(ctx)
	if m == nil {
		return a.RoleStore.RevertExpiredRoleGrants(ctx, userID, now)
	}
	if userID == "" {
		m.clear()
	} else {
		m.forget(userID)
	}
	ended, err := a.RoleStore.RevertExpiredRoleGrants(ctx, userID, now)
	// The users table changed even if the call failed halfway, so drop on every outcome.
	if userID == "" {
		m.clear()
	} else {
		m.forget(userID)
	}
	for _, g := range ended {
		m.forget(g.UserID)
	}
	return ended, err
}
