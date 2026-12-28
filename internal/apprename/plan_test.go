package apprename

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuild(t *testing.T) {
	svc := store.DesiredService{Name: "web", Domains: []string{"a.example.com"}, Volumes: []store.ServiceVolume{{Name: "app-web-data"}}}
	for _, tc := range []struct {
		name, to string
		taken    bool
		want     bool
	}{
		{"free name", "shop", false, true},
		{"taken", "shop", true, false},
		{"invalid", "Shop!", false, false},
		{"preview suffix", "shop-pr-3", false, false},
	} {
		got := Build(svc, tc.to, tc.taken, false)
		if got.Possible != tc.want || (!tc.want && len(got.Problems) == 0) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}
