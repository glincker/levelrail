package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedListUsers(tb testing.TB, rt *Router, db *store.DB, n int) *http.Cookie {
	tb.Helper()
	ctx := context.Background()
	if err := BootstrapAdmin(ctx, db, testAdminUsername, testAdminPassword); err != nil {
		tb.Fatal(err)
	}
	cookie, err := loginTestSessionSlow(rt, db)
	if err != nil {
		tb.Fatal(err)
	}
	role := store.Role{ID: "role_bench", Name: "bench", Visibility: "all", Abilities: []string{AbilityRead}}
	if err := db.CreateRole(ctx, role); err != nil {
		tb.Fatal(err)
	}
	for i := range n {
		id := "user_" + strconv.Itoa(i)
		if err := db.CreateUser(ctx, store.User{ID: id, Email: id + "@example.com", DisplayName: id, CreatedAt: time.Now()}); err != nil {
			tb.Fatal(err)
		}
		if err := db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oid_" + id, UserID: id, Provider: "github", ProviderUserID: id, CreatedAt: time.Now()}); err != nil {
			tb.Fatal(err)
		}
		if err := db.SetUserRole(ctx, id, role.ID); err != nil {
			tb.Fatal(err)
		}
		if i%10 == 0 {
			if _, err := db.GrantTimedRole(ctx, id, role.ID, "admin", time.Now().Add(time.Hour), time.Now()); err != nil {
				tb.Fatal(err)
			}
		}
	}
	return cookie
}

func listUsersBody(tb testing.TB, rt *Router, cookie *http.Cookie) string {
	tb.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	rt.handleListUsers(rec, req)
	if rec.Code != http.StatusOK {
		tb.Fatal(rec.Code, rec.Body.String())
	}
	if n := strings.Count(rec.Body.String(), `"email"`); n < 12 {
		tb.Fatalf("listed %d users, want all of them", n)
	}
	return rec.Body.String()
}

func BenchmarkUserList200(b *testing.B) {
	rt, db := newTestRouter(b)
	cookie := seedListUsers(b, rt, db, 200)
	for b.Loop() {
		listUsersBody(b, rt, cookie)
	}
}

// Hiding the batch methods forces the per-user path, which the batch must equal.
func TestUserListBatchSameJSON(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := seedListUsers(t, rt, db, 12)
	got := listUsersBody(t, rt, cookie)
	rt.roles = struct{ RoleStore }{rt.roles}
	rt.oauthIdentities = struct{ OAuthIdentityStore }{rt.oauthIdentities}
	if want := listUsersBody(t, rt, cookie); got != want {
		t.Errorf("batched JSON differs:\n%s\n%s", got, want)
	}
}
