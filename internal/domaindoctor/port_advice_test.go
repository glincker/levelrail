package domaindoctor

import (
	"strings"
	"testing"
)

func TestPortAdvice(t *testing.T) {
	for _, tc := range []struct {
		public, listen int
		want           string
	}{
		{443, 18443, "Forward port 443 on your router or NAS to port 18443"},
		{443, 443, "Open port 443"},
		{80, 0, "Open port 80"},
	} {
		got := portAdvice(tc.public, tc.listen)
		if !strings.HasPrefix(got, tc.want) || !strings.Contains(got, "tunnel") {
			t.Errorf("portAdvice(%d, %d) = %q, want prefix %q and a tunnel note", tc.public, tc.listen, got, tc.want)
		}
	}
}
