package store

import "testing"

func TestResolveSelfHealPrecedence(t *testing.T) {
	cases := []struct {
		name   string
		health *ServiceHealth
		def    bool
		want   bool
		source string
	}{
		{"no health follows default on", nil, true, true, SelfHealFromInstance},
		{"no health follows default off", nil, false, false, SelfHealFromInstance},
		{"spec off beats default", &ServiceHealth{SelfHealOff: true}, true, false, SelfHealFromSpec},
		{"spec on beats default", &ServiceHealth{SelfHealOn: true}, false, true, SelfHealFromSpec},
		{"override on beats spec", &ServiceHealth{SelfHealOff: true, SelfHealOverride: SelfHealOn}, false, true, SelfHealFromOverride},
		{"override off beats spec", &ServiceHealth{SelfHealOn: true, SelfHealOverride: SelfHealOff}, true, false, SelfHealFromOverride},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, source := ResolveSelfHeal(tc.health, tc.def)
			if got != tc.want || source != tc.source {
				t.Fatalf("got %v from %s, want %v from %s", got, source, tc.want, tc.source)
			}
		})
	}
}
