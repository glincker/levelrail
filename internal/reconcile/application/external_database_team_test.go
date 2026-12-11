package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type teamExternalStore struct {
	*store.DB
	appTeam string
	rec     store.ExternalDatabase
}

func (s teamExternalStore) OwnerOfApp(context.Context, string) (*store.ResourceOwner, error) {
	return &store.ResourceOwner{TeamID: s.appTeam}, nil
}

func (s teamExternalStore) TeamOfProject(context.Context, string) (string, error) {
	return "team-a", nil
}

func (s teamExternalStore) GetExternalDatabase(context.Context, string) (*store.ExternalDatabase, error) {
	return &s.rec, nil
}

func TestLookupExternalStaysWithinTeam(t *testing.T) {
	tests := []struct {
		name, appTeam, project string
		want                   bool
	}{
		{"same team project", "team-a", "p1", true},
		{"other team", "team-b", "p1", false},
		{"no project, default team", store.DefaultTeamID, "", true},
		{"no project, other team", "team-b", "", false},
	}
	for _, tt := range tests {
		fake := teamExternalStore{appTeam: tt.appTeam, rec: store.ExternalDatabase{Name: "ledger", ProjectID: tt.project}}
		c := &Controller{serviceName: "web", databases: fake}
		got, err := c.lookupExternal(context.Background(), "ledger")
		if err != nil || (got != nil) != tt.want {
			t.Errorf("%s: got %v, %v", tt.name, got, err)
		}
	}
}
