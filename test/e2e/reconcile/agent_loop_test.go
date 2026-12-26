package reconcile

import (
	"strconv"
	"strings"
	"testing"
)

// newestVersion returns the highest dotted numeric version in vs.
func newestVersion(vs []string) string {
	best, bestParts := "", []int(nil)
	for _, v := range vs {
		parts, ok := versionParts(v)
		if !ok {
			continue
		}
		if bestParts == nil || versionLess(bestParts, parts) {
			best, bestParts = v, parts
		}
	}
	return best
}

func versionParts(v string) ([]int, bool) {
	fields := strings.Split(v, ".")
	out := make([]int, len(fields))
	for i, s := range fields {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func versionLess(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

func TestNewestVersion(t *testing.T) {
	tests := []struct {
		in   []string
		want string
	}{
		{[]string{"1.0.0", "1.1.0"}, "1.1.0"},
		{[]string{"1.10.0", "1.9.0"}, "1.10.0"},
		{[]string{"2", "1.9.9"}, "2"},
		{[]string{"x", "0.1"}, "0.1"},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := newestVersion(tt.in); got != tt.want {
			t.Errorf("newestVersion(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
