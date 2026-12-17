package store

import "testing"

func TestKeepComposeHealthStoredSelfHealOverrideWins(t *testing.T) {
	cases := []struct {
		name, next, prev, want string
	}{
		{"rollback snapshot cannot bring back an old switch", "on", "off", "off"},
		{"snapshot switch dropped when none is stored", "on", "", ""},
		{"stored switch kept when the spec has none", "", "off", "off"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := KeepComposeHealth(&ServiceHealth{SelfHealOverride: tc.next}, &ServiceHealth{SelfHealOverride: tc.prev})
			if got == nil || got.SelfHealOverride != tc.want {
				t.Fatalf("got %+v, want override %q", got, tc.want)
			}
		})
	}
}
