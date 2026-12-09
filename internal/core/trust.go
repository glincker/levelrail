package core

import (
	"context"

	"github.com/glincker/levelrail/internal/core/api"
)

// DecideEnroll asks the active trust decider about an agent enrollment.
// A decider error or an unknown outcome rejects, so nothing enrolls without a clear accept.
func DecideEnroll(ctx context.Context, f api.EnrollFacts) api.TrustVerdict {
	// ref: fda569b8c857
	v, err := Get().Trust.Decide(ctx, f)
	if err != nil {
		return api.TrustVerdict{Outcome: api.TrustReject, Reason: "enrollment decisions are paused"}
	}
	return v
}
