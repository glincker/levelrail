package api

import (
	"slices"
	"testing"
)

func TestStaleIPv6Addresses(t *testing.T) {
	server := []string{"203.0.113.10", "2001:db8:1::10"}
	for name, tc := range map[string]struct {
		resolved, expected, want []string
	}{
		"old host left behind":  {[]string{"203.0.113.10", "2001:db8:9::1"}, server, []string{"2001:db8:9::1"}},
		"server has no ipv6":    {[]string{"203.0.113.10", "2001:db8:9::1"}, server[:1], []string{"2001:db8:9::1"}},
		"same /64 is ours":      {[]string{"203.0.113.10", "2001:db8:1::beef"}, server, nil},
		"one of two is ours":    {[]string{"2001:db8:9::1", "2001:db8:1::10"}, server, nil},
		"own tailnet ipv6":      {[]string{"100.101.2.3", "fd7a:115c:a1e0::1"}, []string{"100.101.2.3", "fd7a:115c:a1e0::1"}, nil},
		"other tailnet device":  {[]string{"100.101.2.3", "fd7a:115c:a1e0::2"}, []string{"100.101.2.3", "fd7a:115c:a1e0::1"}, []string{"fd7a:115c:a1e0::2"}},
		"own ipv6 not known":    {[]string{"100.101.2.3", "fd7a:115c:a1e0::2"}, []string{"100.101.2.3"}, nil},
		"public ipv6 left over": {[]string{"100.101.2.3", "2001:db8:9::1"}, []string{"100.101.2.3"}, []string{"2001:db8:9::1"}},
		"tailnet ip, public":    {[]string{"203.0.113.10", "fd7a:115c:a1e0::2"}, server, []string{"fd7a:115c:a1e0::2"}},
		"no aaaa record at all": {[]string{"203.0.113.10"}, server, nil},
	} {
		if got := staleIPv6Addresses(tc.resolved, tc.expected); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
