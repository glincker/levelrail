package ingress

import (
	"slices"
	"testing"
)

func TestLANSubjects(t *testing.T) {
	hosts := []string{"a.home.example.com", "b.home.example.com", "home.example.com", "x.y.home.example.com", "other.example.com"}
	subjects, perHost := lanSubjects(hosts, "home.example.com", true)
	if want := []string{"home.example.com", "x.y.home.example.com", "other.example.com", "*.home.example.com"}; !slices.Equal(subjects, want) {
		t.Errorf("subjects = %v, want %v", subjects, want)
	}
	if want := []string{"home.example.com", "x.y.home.example.com"}; !slices.Equal(perHost, want) {
		t.Errorf("perHost = %v, want %v", perHost, want)
	}
	for name, off := range map[string]struct {
		domain string
		dns    bool
	}{"no domain": {"", true}, "no provider": {"home.example.com", false}} {
		got, per := lanSubjects(hosts, off.domain, off.dns)
		if !slices.Equal(got, hosts) || per != nil {
			t.Errorf("%s: got %v %v, want hosts unchanged", name, got, per)
		}
	}
}
