package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestResolveRegistryAuthKeepsLoginOnItsRegistry(t *testing.T) {
	t.Parallel()
	creds := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
		"rc1": {ID: "rc1", RegistryHost: "reg.example", Username: "u"},
	}}
	secrets := newFakeSecretResolver(map[string]string{"registry-credential/rc1/password": "pw"}) //nolint:gosec // fake fixture
	c := New("web", &fakeStore{}, newFakeRuntime(0), WithRegistryCredentials(creds), WithSecretResolver(secrets))

	auth, err := c.resolveRegistryAuth(context.Background(), "rc1", "evil.example/team/web:1")
	if err != nil || auth != nil {
		t.Fatalf("foreign host: auth=%v err=%v, want anonymous", auth != nil, err)
	}
	auth, err = c.resolveRegistryAuth(context.Background(), "rc1", "reg.example/team/web:1")
	if err != nil || auth == nil || auth.Password != "pw" {
		t.Fatalf("own host: err=%v, want the stored login", err)
	}
}
