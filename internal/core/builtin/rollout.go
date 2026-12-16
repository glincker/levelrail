package builtin

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/core/adapt"
)

// JudgeCanary keeps the server's own stage machine: roll back on a breach, hold until traffic and time allow, then advance.
func (engine) JudgeCanary(_ context.Context, f api.CanaryFacts) (api.CanaryVerdict, error) {
	// ref: 3d74cea378c4
	return adapt.CanaryDecisionToVerdict(canary.Decide(adapt.CanaryInputFromFacts(f))), nil
}
