package statuspage

import (
	"strings"
	"testing"
)

func TestUptimeBarsCanShrinkOnNarrowScreens(t *testing.T) {
	for _, want := range []string{".bar{flex:1;min-width:0;", "@media (max-width:480px){.bars{gap:1px}"} {
		if !strings.Contains(pageHead, want) {
			t.Errorf("page style misses %q", want)
		}
	}
}
