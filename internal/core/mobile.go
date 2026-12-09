package core

import (
	"context"

	"github.com/glincker/levelrail/internal/core/api"
)

// DecidePair asks the active mobile decider whether a device may pair.
// A decider error denies, so a failing engine never widens access.
func DecidePair(ctx context.Context, r api.PairRequest) api.PairDecision {
	// ref: 9158108e8412
	d, err := Get().Mobile.DecidePairing(ctx, r)
	if err != nil {
		return api.PairDecision{Reason: "mobile pairing decisions are paused"}
	}
	return d
}
