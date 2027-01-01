package trafficpolicy

import "testing"

func TestShadowWarnings(t *testing.T) {
	prefix := func(p string) Match { return Match{Kind: MatchPrefix, Path: p} }
	exact := func(p string) Match { return Match{Kind: MatchExact, Path: p} }
	regex := func(p string) Match { return Match{Kind: MatchRegex, Path: p} }
	get := Match{Kind: MatchPrefix, Path: "/api", Methods: []string{"GET"}}
	beta := Match{Kind: MatchPrefix, Path: "/api", Headers: []HeaderMatch{{Name: "X-Beta", Value: "1"}}}
	tests := []struct {
		name           string
		earlier, later Match
		shadowed       bool
	}{
		{"wider prefix first", prefix("/api"), prefix("/api/v2"), true},
		{"narrower prefix first", prefix("/api/v2"), prefix("/api"), false},
		{"sibling segment", prefix("/api"), prefix("/apix"), false},
		{"prefix covers exact", prefix("/api"), exact("/api/health"), true},
		{"root covers regex", prefix("/"), regex("^/x"), true},
		{"regex covers exact", regex("^/api"), exact("/api"), true},
		{"regex against prefix is unknown", regex("^/api"), prefix("/api"), false},
		{"exact does not cover prefix", exact("/api"), prefix("/api"), false},
		{"method limited first", get, prefix("/api"), false},
		{"method limited later", prefix("/api"), get, true},
		{"header limited first", beta, prefix("/api"), false},
		{"header limited later", prefix("/api"), beta, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ShadowWarnings(&Forwarders{Rules: []Forwarder{{Match: tt.earlier}, {Match: tt.later}}})
			if (len(got) == 1) != tt.shadowed {
				t.Errorf("warnings = %v, want shadowed %t", got, tt.shadowed)
			}
		})
	}
}
