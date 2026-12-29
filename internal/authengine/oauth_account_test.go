package authengine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func accountEngine(t *testing.T) (*Engine, *store.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, id := range []string{"u1", "u2"} {
		if err := db.CreateUser(ctx, store.User{ID: id, Email: id + "@example.com", DisplayName: id, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			`INSERT INTO theauth_users (id, email, created_at, updated_at) VALUES ('e' || ?1, ?1 || '@example.com', 0, 0)`,
			`INSERT INTO authengine_user_map (legacy_id, engine_id) VALUES (?1, 'e' || ?1)`,
		} {
			if _, err := db.ExecContext(ctx, q, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &Engine{db: db.DB, oauth: &oauthRuntime{db: db.DB, key: make([]byte, 32)}}, db
}

func identityRows(t *testing.T, db *store.DB) (platform, library int) {
	t.Helper()
	if err := db.QueryRowContext(context.Background(), `SELECT (SELECT COUNT(*) FROM user_oauth_identities),
		(SELECT COUNT(*) FROM theauth_oauth_accounts)`).Scan(&platform, &library); err != nil {
		t.Fatal(err)
	}
	return platform, library
}

func TestLinkAndUnlinkAccountWriteBothTables(t *testing.T) {
	ctx := context.Background()
	e, db := accountEngine(t)
	link := store.OAuthIdentity{ID: "oid_1", UserID: "u1", Provider: store.OAuthProviderGitHub, ProviderUserID: "x", AccountLabel: "u1@example.com", CreatedAt: time.Now()}

	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_link BEFORE INSERT ON theauth_oauth_accounts BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatal(err)
	}
	if err := e.LinkAccount(ctx, link); err == nil {
		t.Fatal("link succeeded with a failing library write")
	}
	if p, l := identityRows(t, db); p != 0 || l != 0 {
		t.Fatalf("after failed link: platform %d library %d, want 0 0", p, l)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_link`); err != nil {
		t.Fatal(err)
	}

	if err := e.LinkAccount(ctx, link); err != nil {
		t.Fatal(err)
	}
	other := link
	other.ID, other.UserID = "oid_2", "u2"
	if err := e.LinkAccount(ctx, other); !errors.Is(err, store.ErrOAuthIdentityAlreadyLinked) {
		t.Fatalf("second owner: got %v", err)
	}

	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_unlink BEFORE DELETE ON user_oauth_identities BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatal(err)
	}
	if err := e.UnlinkAccount(ctx, "u1", store.OAuthProviderGitHub); err == nil {
		t.Fatal("unlink succeeded with a failing platform write")
	}
	if p, l := identityRows(t, db); p != 1 || l != 1 {
		t.Fatalf("after failed unlink: platform %d library %d, want 1 1", p, l)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_unlink`); err != nil {
		t.Fatal(err)
	}

	if err := e.UnlinkAccount(ctx, "u1", store.OAuthProviderGitHub); err != nil {
		t.Fatal(err)
	}
	if p, l := identityRows(t, db); p != 0 || l != 0 {
		t.Fatalf("after unlink: platform %d library %d, want 0 0", p, l)
	}
	if err := e.UnlinkAccount(ctx, "u1", store.OAuthProviderGitHub); !errors.Is(err, store.ErrOAuthIdentityNotFound) {
		t.Fatalf("unlink twice: got %v", err)
	}
}

func TestLinkAccountRefusesLibraryOnlyOwner(t *testing.T) {
	ctx := context.Background()
	e, db := accountEngine(t)
	if err := e.LinkOAuthIdentity(ctx, "u2", store.OAuthProviderGitHub, "x"); err != nil {
		t.Fatal(err)
	}
	err := e.LinkAccount(ctx, store.OAuthIdentity{ID: "oid_1", UserID: "u1", Provider: store.OAuthProviderGitHub, ProviderUserID: "x", CreatedAt: time.Now()})
	if !errors.Is(err, store.ErrOAuthIdentityAlreadyLinked) {
		t.Fatalf("got %v", err)
	}
	if p, l := identityRows(t, db); p != 0 || l != 1 {
		t.Fatalf("platform %d library %d, want 0 1", p, l)
	}
}
