package deploy

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type scopedMatchStore struct {
	*fakeServiceStore
	teams map[string]string
}

func (s *scopedMatchStore) GetProjectOrganizationID(_ context.Context, id string) (string, error) {
	return s.teams[id], nil
}

func TestPullCredentialIDHostMatchStaysWithinScope(t *testing.T) {
	st := &scopedMatchStore{
		fakeServiceStore: &fakeServiceStore{registryCredentials: map[string]store.RegistryCredential{
			"c": {ID: "rc1", RegistryHost: "ghcr.io"},
		}},
		teams: map[string]string{"p_def": store.DefaultTeamID, "p_other": "org_other"},
	}
	p := &Pipeline{store: st, matchCredentialByHost: func(context.Context) bool { return true }}
	for project, want := range map[string]string{"": "rc1", "p_def": "rc1", "p_other": ""} {
		got, err := p.pullCredentialID(context.Background(), store.DesiredService{Image: "ghcr.io/o/a:1", ProjectID: project})
		if err != nil || got != want {
			t.Errorf("project %q: got %q, %v; want %q", project, got, err, want)
		}
	}
}
