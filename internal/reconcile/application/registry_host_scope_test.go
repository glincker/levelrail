package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type scopedCredStore struct {
	*fakeRegistryCredentialStore
	teams map[string]string
}

func (s *scopedCredStore) GetProjectOrganizationID(_ context.Context, projectID string) (string, error) {
	return s.teams[projectID], nil
}

func TestRegistryHostMatchStaysWithinAppScope(t *testing.T) {
	creds := &scopedCredStore{
		fakeRegistryCredentialStore: &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
			"regcred_1": {ID: "regcred_1", Name: "ghcr-bot", RegistryHost: "ghcr.io", Username: "bot"},
		}},
		teams: map[string]string{"p_default": store.DefaultTeamID, "p_other": "org_other"},
	}
	secrets := newFakeSecretResolver(map[string]string{ //nolint:gosec // fake fixture
		"registry-credential/regcred_1/password": "tok",
	})
	for project, wantMatch := range map[string]bool{"": true, "p_default": true, "p_other": false, "p_unknown_scope": true} {
		rt := newFakeRuntime(0)
		desired := &store.DesiredService{Name: "web", Image: "ghcr.io/org/app:v1", Port: 80, ProjectID: project}
		c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(creds), WithSecretResolver(secrets),
			WithRegistryCredentialHostMatch(func(context.Context) bool { return true }))
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("project %q: Reconcile() error = %v", project, err)
		}
		if got := rt.lastCreateSpec.RegistryAuth != nil; got != wantMatch {
			t.Errorf("project %q: matched = %v, want %v", project, got, wantMatch)
		}
	}
}

func TestRegistryHostMatchSkipsAMarkedService(t *testing.T) {
	creds := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
		"regcred_1": {ID: "regcred_1", RegistryHost: "ghcr.io", Username: "bot"},
	}}
	secrets := newFakeSecretResolver(map[string]string{ //nolint:gosec // fake fixture
		"registry-credential/regcred_1/password": "tok",
	})
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "ghcr.io/org/app:v1", Port: 80, Labels: map[string]string{spec.NoRegistryMatchLabel: "true"}}
	c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(creds), WithSecretResolver(secrets),
		WithRegistryCredentialHostMatch(func(context.Context) bool { return true }))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.lastCreateSpec.RegistryAuth != nil {
		t.Fatal("a marked service must pull without a stored credential")
	}
}
