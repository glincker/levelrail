package deploy

import (
	"context"
	"slices"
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

func TestDeployHostMatchStaysWithinTeam(t *testing.T) {
	cases := []struct {
		name    string
		req     Request
		wantIDs []string
	}{
		{"request in other team", Request{ProjectID: "p_other"}, nil},
		{"stored row in other team", Request{Stored: &store.DesiredService{Name: "web", ProjectID: "p_other"}}, nil},
		{"default team", Request{ProjectID: "p_def"}, []string{"rc1"}},
		{"no project", Request{}, []string{"rc1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &scopedMatchStore{
				fakeServiceStore: &fakeServiceStore{registryCredentials: map[string]store.RegistryCredential{
					"c": {ID: "rc1", Name: "c", RegistryHost: "ghcr.io"},
				}},
				teams: map[string]string{"p_def": store.DefaultTeamID, "p_other": "org_other"},
			}
			auth := &recordingAuthSource{}
			p := New(&fakeBuilder{}, st, WithImageResolver(&fakeResolver{}), WithRegistryAuthSource(auth),
				WithSupplyChain(&fakeImageSupplyChain{}), WithRegistryCredentialHostMatch(func(context.Context) bool { return true }))
			svc := imageService()
			svc.Build.Image = "ghcr.io/org/pkg:v2"
			tc.req.ServiceName, tc.req.Service = "web", svc
			if _, err := p.Deploy(context.Background(), tc.req, nil); err != nil {
				t.Fatalf("Deploy() error = %v", err)
			}
			if !slices.Equal(auth.ids, tc.wantIDs) {
				t.Errorf("credentials used = %v, want %v", auth.ids, tc.wantIDs)
			}
		})
	}
}
