package hostconfig

import (
	"strings"

	"github.com/glincker/levelrail/internal/deviceconfig"
)

// SafeLines are the lines a restore would add back that hold no left-out secret, so they can be pasted by hand.
func SafeLines(diff []deviceconfig.Line) []string {
	// ref: b337c8f5584e
	out := []string{}
	for _, l := range diff {
		if l.Op == "+" && !strings.Contains(l.Text, redactedValue) {
			out = append(out, l.Text)
		}
	}
	return out
}
