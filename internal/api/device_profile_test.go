package api

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/authengine"
)

func TestNarrowDeviceAbilities(t *testing.T) {
	cases := []struct {
		name             string
		grant, ask, want []string
	}{
		{"full request keeps grant", []string{AbilityRead, AbilityWrite}, authengine.EngineAbilities(), []string{AbilityRead, AbilityWrite}},
		{"intersection", []string{AbilityRead, AbilityWrite}, deviceProfiles["deploy"], []string{AbilityRead}},
		{"root approver gets only the profile", []string{AbilityRoot}, deviceProfiles["read"], []string{AbilityRead}},
		{"nothing shared", []string{AbilityWrite}, deviceProfiles["read"], []string{}},
	}
	for _, tc := range cases {
		if got := narrowDeviceAbilities(tc.grant, tc.ask); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
