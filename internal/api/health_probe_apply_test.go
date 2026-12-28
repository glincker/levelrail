package api

import "testing"

func TestProposeHealthPath(t *testing.T) {
	ok := func(p string) healthDiscoveryAttempt { return healthDiscoveryAttempt{Path: p, Success: true} }
	bad := func(p string) healthDiscoveryAttempt { return healthDiscoveryAttempt{Path: p} }
	for _, tc := range []struct {
		name string
		in   []healthDiscoveryAttempt
		want string
	}{
		{"specific path beats root", []healthDiscoveryAttempt{ok("/"), ok("/healthz")}, "/healthz"},
		{"root only", []healthDiscoveryAttempt{bad("/health"), ok("/")}, "/"},
		{"nothing answers", []healthDiscoveryAttempt{bad("/health"), bad("/")}, ""},
	} {
		if got := proposeHealthPath(tc.in); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
