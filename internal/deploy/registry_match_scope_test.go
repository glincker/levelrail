package deploy

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type scopedMatchStore struct {
	*fakeServiceStore
	teams  map[string]string
	rows   map[string]store.DesiredService
	getErr error
}

func (s *scopedMatchStore) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	if row, ok := s.rows[name]; ok {
		return &row, nil
	}
	return nil, store.ErrServiceNotFound
}

func (s *scopedMatchStore) GetProjectOrganizationID(_ context.Context, id string) (string, error) {
	return s.teams[id], nil
}

func TestDeployHostMatchStaysWithinTeam(t *testing.T) {
	cases := []struct {
		name    string
		req     Request
		rows    map[string]store.DesiredService
		wantIDs []string
	}{
		{"request in other team", Request{ProjectID: "p_other"}, nil, nil},
		{"stored row in other team", Request{Stored: &store.DesiredService{Name: "web", ProjectID: "p_other"}}, nil, nil},
		{"default team", Request{ProjectID: "p_def"}, nil, []string{"rc1"}},
		{"no project", Request{}, nil, []string{"rc1"}},
		{"saved row in default team", Request{}, map[string]store.DesiredService{"web": {Name: "web", ProjectID: "p_def"}}, []string{"rc1"}},
		{"preview prefers parent project over stale row", Request{Preview: true, ProjectID: "p_def"}, map[string]store.DesiredService{"web": {Name: "web", ProjectID: "p_other"}}, []string{"rc1"}},
		{"saved row in other team beats default request", Request{ProjectID: "p_def"}, map[string]store.DesiredService{"web": {Name: "web", ProjectID: "p_other"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &scopedMatchStore{
				fakeServiceStore: &fakeServiceStore{registryCredentials: map[string]store.RegistryCredential{
					"c": {ID: "rc1", Name: "c", RegistryHost: "ghcr.io"},
				}},
				teams: map[string]string{"p_def": store.DefaultTeamID, "p_other": "org_other"},
				rows:  tc.rows,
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

func TestPullCredentialSkipsHostMatchOnLookupError(t *testing.T) {
	st := &scopedMatchStore{
		fakeServiceStore: &fakeServiceStore{registryCredentials: map[string]store.RegistryCredential{
			"c": {ID: "rc1", Name: "c", RegistryHost: "ghcr.io"},
		}},
		teams:  map[string]string{"p_def": store.DefaultTeamID},
		getErr: errors.New("db down"),
	}
	p := New(&fakeBuilder{}, st, WithRegistryCredentialHostMatch(func(context.Context) bool { return true }))
	proj := p.requestProjectID(context.Background(), Request{ProjectID: "p_def"}, "web")
	id, err := p.pullCredentialID(context.Background(), store.DesiredService{Name: "web", Image: "ghcr.io/org/pkg:v2"}, proj)
	if err != nil || id != "" {
		t.Errorf("pullCredentialID() = %q, %v, want no credential", id, err)
	}
}
