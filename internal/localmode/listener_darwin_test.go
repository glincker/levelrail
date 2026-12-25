//go:build darwin

package localmode

import "testing"

func TestLsofLoopbackHeldByUser(t *testing.T) {
	mine := func(_, uid string) bool { return uid == "501" }
	for name, tc := range map[string]struct {
		out  string
		want bool
	}{
		"mine":                    {"p10\nu501\nf5\nn127.0.0.1:8080\n", true},
		"another user":            {"p10\nu502\nf5\nn127.0.0.1:8080\n", false},
		"another user's wildcard": {"p10\nu501\nf5\nn127.0.0.1:8080\np11\nu502\nf5\nn*:8080\n", false},
		"no user reported":        {"p10\nu501\nf5\nn127.0.0.1:9000\np11\nf5\nn127.0.0.1:8080\n", false},
		"only a wildcard":         {"p10\nu501\nf5\nn*:8080\n", false},
		"nothing":                 {"", false},
	} {
		if got := lsofLoopbackHeldBy(tc.out, 8080, mine); got != tc.want {
			t.Errorf("%s = %v, want %v", name, got, tc.want)
		}
	}
}
