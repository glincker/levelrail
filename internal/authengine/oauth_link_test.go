package authengine

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	theauth "github.com/glincker/theauth-go/v2"
	_ "modernc.org/sqlite"

	"github.com/glincker/levelrail/internal/store"
)

func linkRuntime(t *testing.T) *oauthRuntime {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, q := range []string{
		`CREATE TABLE users (id TEXT, email TEXT, display_name TEXT, created_at TEXT)`,
		`CREATE TABLE authengine_user_map (legacy_id TEXT, engine_id TEXT)`,
		`CREATE TABLE theauth_oauth_accounts (provider TEXT, provider_user_id TEXT)`,
		`CREATE TABLE user_oauth_identities (user_id TEXT, provider TEXT, provider_user_id TEXT)`,
		`CREATE TABLE theauth_users (id TEXT, email TEXT)`,
		`INSERT INTO users VALUES ('u1', 'member@example.com', 'M', '2026-01-01T00:00:00Z'), ('r1', 'root@example.com', 'R', '2026-01-01T00:00:00Z')`,
		`INSERT INTO authengine_user_map VALUES ('u1', 'e1'), ('r1', 'e2')`,
		`INSERT INTO theauth_users VALUES ('e1', 'old@example.com'), ('e9', 'orphan@example.com')`,
		`INSERT INTO theauth_oauth_accounts VALUES ('google', 'sub-linked')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return &oauthRuntime{db: db}
}

func TestCheckSignup_EmailNeverLinks(t *testing.T) {
	rt := linkRuntime(t)
	const tenant = "11111111-2222-3333-4444-555555555555"
	jit := store.OAuthSSOPolicy{JITProvisioning: true}
	cases := []struct {
		name     string
		provider string
		tenant   string
		sub      string
		email    string
		wantErr  error
	}{
		{"account email is refused", store.OAuthProviderGoogle, "", "s1", "member@example.com", errEmailInUse},
		{"case does not matter", store.OAuthProviderGoogle, "", "s2", "Member@Example.com", errEmailInUse},
		{"root email is refused", store.OAuthProviderGoogle, "", "s3", "root@example.com", errEmailInUse},
		{"configured microsoft tenant is refused too", store.OAuthProviderMicrosoft, tenant, "s4", "member@example.com", errEmailInUse},
		{"earlier library email of an account is refused", store.OAuthProviderGoogle, "", "s5", "old@example.com", errEmailInUse},
		{"stored link signs in", store.OAuthProviderGoogle, "", "sub-linked", "member@example.com", nil},
		{"new address is provisioned", store.OAuthProviderGoogle, "", "s6", "new@example.com", nil},
		{"leftover library user without an account", store.OAuthProviderGoogle, "", "s7", "orphan@example.com", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := &theauth.ProviderUser{ID: tc.sub, Email: tc.email, EmailVerified: true}
			err := rt.checkSignup(context.Background(), tc.provider, store.OAuthProviderSettings{TenantID: tc.tenant, SSOPolicy: jit}, info)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCheckSignup_LeftoverLibraryUserFollowsSignupRules(t *testing.T) {
	rt := linkRuntime(t)
	info := &theauth.ProviderUser{ID: "s8", Email: "orphan@example.com", EmailVerified: true}
	settings := store.OAuthProviderSettings{AllowedEmailDomain: "corp.test", SSOPolicy: store.OAuthSSOPolicy{JITProvisioning: true}}
	if err := rt.checkSignup(context.Background(), store.OAuthProviderGoogle, settings, info); !errors.Is(err, errDomainNotAllowed) {
		t.Fatalf("got %v, want errDomainNotAllowed", err)
	}
	settings.AllowedEmailDomain = ""
	if err := rt.checkSignup(context.Background(), store.OAuthProviderGoogle, settings, info); err != nil {
		t.Fatal(err)
	}
	held, err := rowExists(context.Background(), rt.db, `SELECT 1 FROM theauth_users WHERE id = 'e9'`)
	if err != nil || held {
		t.Fatalf("leftover library user kept: %v %v", held, err)
	}
}

func TestRefuseEmailLink(t *testing.T) {
	flow := &oauthFlow{}
	ctx := context.WithValue(context.Background(), flowKey{}, flow)
	if _, err := refuseEmailLink(ctx, theauth.OAuthConflictPayload{}); !errors.Is(err, errEmailInUse) {
		t.Fatalf("got %v, want errEmailInUse", err)
	}
	if flow.code != OAuthErrEmailInUse {
		t.Errorf("code = %q", flow.code)
	}
}

func TestEmailTrusted(t *testing.T) {
	const provider, email = store.OAuthProviderOIDC, "dev@example.com"
	passed := func(verified bool) *oauthFlow {
		f := &oauthFlow{}
		f.record(OAuthIdentityFacts{Provider: provider, ProviderUserID: "sub", Email: "Dev@Example.com", EmailVerified: verified})
		f.identify(provider, "sub")
		return f
	}
	refused := passed(true)
	refused.fail(OAuthErrDomainNotAllowed)
	ungated := &oauthFlow{}
	ungated.record(OAuthIdentityFacts{Provider: provider, ProviderUserID: "sub", Email: email, EmailVerified: true})
	cases := []struct {
		name            string
		flow            *oauthFlow
		provider, email string
		want            bool
	}{
		{"verified and gate passed", passed(true), provider, email, true},
		{"provider did not verify the email", passed(false), provider, email, false},
		{"gate refused the sign-in", refused, provider, email, false},
		{"gate never passed", ungated, provider, email, false},
		{"another address", passed(true), provider, "other@example.com", false},
		{"another provider", passed(true), store.OAuthProviderGoogle, email, false},
		{"outside a platform sign-in", nil, provider, email, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.flow != nil {
				ctx = context.WithValue(ctx, flowKey{}, tc.flow)
			}
			if got, err := emailTrusted(ctx, tc.provider, tc.email); err != nil || got != tc.want {
				t.Errorf("emailTrusted = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}
