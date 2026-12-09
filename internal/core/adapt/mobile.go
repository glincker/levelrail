package adapt

import (
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/core/api"
)

// PairRequest builds the pairing decider input from what the server already verified.
func PairRequest(name, platform string, held []string, ttl time.Duration) api.PairRequest {
	// ref: fb8fb97caa2e
	return api.PairRequest{DeviceName: name, Platform: platform, Abilities: slices.Clone(held), TTLSecs: int64(ttl / time.Second)}
}

// ApplyPairDecision enforces a verdict: a denial, an empty grant or anything above the
// ceiling the server computed is refused, so a decider can only narrow access.
func ApplyPairDecision(held []string, ttl time.Duration, d api.PairDecision) ([]string, time.Duration, bool) {
	if !d.Allowed {
		return nil, 0, false
	}
	granted := make([]string, 0, len(d.Abilities))
	for _, a := range d.Abilities {
		if !slices.Contains(held, a) {
			return nil, 0, false
		}
		granted = append(granted, a)
	}
	if len(granted) == 0 {
		return nil, 0, false
	}
	if d.TTLSecs > 0 {
		ttl = min(ttl, time.Duration(d.TTLSecs)*time.Second)
	}
	return granted, ttl, true
}
