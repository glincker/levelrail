package builtin

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
)

// Weights taken off a perfect score per finding severity; info findings never cost points.
const (
	postureCriticalWeight = 40
	postureWarnWeight     = 15
)

// ScorePosture is the basic weighted sum: 100 minus a fixed weight per warn or critical finding, floored at 0.
func (engine) ScorePosture(_ context.Context, f api.PostureFacts) (int, error) {
	// ref: 181f3b149159
	score := 100
	for _, x := range f.Findings {
		switch x.Severity {
		case "critical":
			score -= postureCriticalWeight
		case "warn":
			score -= postureWarnWeight
		}
	}
	return max(score, 0), nil
}
