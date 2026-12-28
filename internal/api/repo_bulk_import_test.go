package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/appwizard"
)

func TestFreeAppName(t *testing.T) {
	long := strings.Repeat("a", appwizard.MaxAppNameLen)
	tests := []struct {
		want  string
		taken []string
		got   string
	}{
		{"web", nil, "web"},
		{"web", []string{"web"}, "web-2"},
		{"web", []string{"web", "web-2"}, "web-3"},
		{long, []string{long}, long[:appwizard.MaxAppNameLen-2] + "-2"},
	}
	for _, tc := range tests {
		taken := map[string]bool{}
		for _, n := range tc.taken {
			taken[n] = true
		}
		if got := freeAppName(tc.want, taken); got != tc.got {
			t.Errorf("freeAppName(%q, %v) = %q, want %q", tc.want, tc.taken, got, tc.got)
		}
	}
}
