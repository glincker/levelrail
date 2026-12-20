package api

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/store"
)

type authMemoKey struct{}

// authMemo holds the session answers for one request, so the auth, team gate,
// ability check and caller helpers read the cookie's session once, not five times.
// It is built per request and dropped with it, never shared across requests.
type authMemo struct {
	mu     sync.Mutex
	cookie string
	pinned *pinnedMemo
	user   *userMemo
	// cache and readOnly hold the per request user rows (see auth_memo.go).
	cache    *userCache
	readOnly bool
}

type pinnedMemo struct {
	sess          session
	rec           *store.APIToken
	found, usable bool
}

type userMemo struct {
	id string
	ok bool
}

func authMemoFrom(ctx context.Context) *authMemo {
	// ref: 4bd6f4ecae48
	m, _ := ctx.Value(authMemoKey{}).(*authMemo)
	return m
}

// authMemoMiddleware attaches the per-request memo once, at the outermost auth consumer.
func authMemoMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authMemoFrom(r.Context()) == nil {
			r = r.WithContext(context.WithValue(r.Context(), authMemoKey{}, newAuthMemo(r)))
		}
		next.ServeHTTP(w, r)
	})
}

// authMemoBypass makes ctx ignore any memo, for loops that re-check a caller over time.
func authMemoBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, authMemoKey{}, (*authMemo)(nil))
}

// pinnedFor returns the memoized pinned answer for this cookie, if one was stored.
func (m *authMemo) pinnedFor(cookie string) (pinnedMemo, bool) {
	if m == nil {
		return pinnedMemo{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pinned == nil || m.cookie != cookie {
		return pinnedMemo{}, false
	}
	out := *m.pinned
	out.sess.pinnedAbilities = slices.Clone(out.sess.pinnedAbilities)
	return out, true
}

func (m *authMemo) storePinned(cookie string, v pinnedMemo) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cookie != cookie {
		m.cookie, m.user = cookie, nil
	}
	v.sess.pinnedAbilities = slices.Clone(v.sess.pinnedAbilities)
	m.pinned = &v
}

func (m *authMemo) userFor(cookie string) (userMemo, bool) {
	if m == nil {
		return userMemo{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.user == nil || m.cookie != cookie {
		return userMemo{}, false
	}
	return *m.user, true
}

func (m *authMemo) storeUser(cookie string, v userMemo) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cookie != cookie {
		m.cookie, m.pinned = cookie, nil
	}
	m.user = &v
}
