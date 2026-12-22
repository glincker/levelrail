package api

import "testing"

// Money parsing must refuse anything that could wrap an int64 or sneak a sign in.
func TestParseMicrosBounds(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"1", 1_000_000, true},
		{"0.5", 500_000, true},
		{"0.0000005", 1, true},
		{"9223372036853", 9223372036853 * 1_000_000, true},
		{"9223372036854", 0, false},
		{"18446744073709.551617", 0, false},
		{"99999999999999999", 0, false},
		{"-1", 0, false},
		{"1e3", 0, false},
		{"1,5", 0, false},
		{".", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := parseMicros(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parseMicros(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
