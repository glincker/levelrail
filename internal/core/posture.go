package core

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
)

// ScorePosture asks the active posture decider; a failing decider scores 0 so the findings still show but nothing looks safe.
func ScorePosture(ctx context.Context, f api.PostureFacts) int {
	// ref: 66e25a782b0d
	s, err := Get().Posture.ScorePosture(ctx, f)
	if err != nil {
		return 0
	}
	return min(max(s, 0), 100)
}
