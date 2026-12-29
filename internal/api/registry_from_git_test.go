package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRegistryHostForGit(t *testing.T) {
	t.Parallel()
	gh := store.GitConnection{Provider: gitProviderGitHub, Host: "github.com"}
	with := func(f func(*store.GitConnection)) store.GitConnection {
		c := gh
		f(&c)
		return c
	}
	for name, tc := range map[string]struct {
		c    store.GitConnection
		want string
	}{
		"unreported scopes": {gh, "ghcr.io"},
		"package scope":     {with(func(c *store.GitConnection) { c.Scopes = "repo, read:packages" }), "ghcr.io"},
		"no package scope":  {with(func(c *store.GitConnection) { c.Scopes = "repo" }), ""},
		"oauth":             {with(func(c *store.GitConnection) { c.ClientID = "cid" }), ""},
		"enterprise host":   {with(func(c *store.GitConnection) { c.Host = "git.example.com" }), ""},
		"gitlab":            {store.GitConnection{Provider: gitProviderGitLab, Host: "gitlab.com", Scopes: "api"}, "registry.gitlab.com"},
	} {
		if got := registryHostForGit(tc.c); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}

func TestRegistryFromGitNeedsRootAndItsOwnHost(t *testing.T) {
	t.Parallel()
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithRegistryCredentialSecrets(secrets))
	conn := seedPATConn(t, db, secrets)
	const list = "/api/v1/connections/compatible?consumer=registry&provider=ghcr.io"
	const create = "/api/v1/registry-credentials"
	root := testAdminTokenFor(t, db)
	writer := seedMatrixToken(t, db, "reg-writer", []string{AbilityRead, AbilityWriteSensitive})

	rec := bindingsDo(t, rt, http.MethodGet, list, root, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), conn.ID) {
		t.Fatalf("root list = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "pat-secret") || strings.Contains(rec.Body.String(), conn.SecretsKey) {
		t.Fatalf("list leaks a secret: %s", rec.Body.String())
	}
	if rec := bindingsDo(t, rt, http.MethodGet, list, writer, ""); strings.Contains(rec.Body.String(), conn.ID) {
		t.Errorf("non root sees the connection: %s", rec.Body.String())
	}

	body := `{"name":"ghcr","registry_host":"ghcr.io","use_connection":"` + conn.ID + `"}`
	if rec := bindingsDo(t, rt, http.MethodPost, create, writer, body); rec.Code != http.StatusForbidden {
		t.Errorf("non root create = %d, want 403", rec.Code)
	}
	elsewhere := strings.Replace(body, `"ghcr.io"`, `"registry.example.com"`, 1)
	if rec := bindingsDo(t, rt, http.MethodPost, create, root, elsewhere); rec.Code != http.StatusBadRequest {
		t.Errorf("other host = %d, want 400", rec.Code)
	}
	rec = bindingsDo(t, rt, http.MethodPost, create, root, body)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "pat-secret") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	creds, err := db.ListRegistryCredentials(t.Context())
	if err != nil || len(creds) != 1 || creds[0].Username != "octocat" {
		t.Fatalf("credentials = %+v %v", creds, err)
	}
	got, err := secrets.Resolve(t.Context(), store.RegistryCredentialSecretsKey(creds[0].ID), "password")
	if err != nil || got != "pat-secret" {
		t.Errorf("registry password not taken from the connection: %v", err)
	}
}

// seedPATConn stores a github.com connection made from a pasted token.
func seedPATConn(t *testing.T, db *store.DB, secrets GitConnSecrets) store.GitConnection {
	t.Helper()
	id, err := store.NewGitConnectionID()
	if err != nil {
		t.Fatal(err)
	}
	c := store.GitConnection{
		ID: id, Provider: gitProviderGitHub, Label: "octocat", Host: "github.com", InstanceURL: "https://github.com",
		SecretsKey: store.GitConnectionSecretsKey(id), AccountID: "1", AccountName: "octocat", CreatedAt: "2026-01-01T00:00:00Z",
	}
	if err := db.CreateGitConnection(t.Context(), c); err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	mustSetGitConnSecret(t, secrets, c.SecretsKey, gitConnAccessTokenKey, "pat-secret")
	mustSetGitConnSecret(t, secrets, c.SecretsKey, gitConnTokenExpiresKey, "99999999999")
	return c
}
