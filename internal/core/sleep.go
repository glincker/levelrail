package core

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
)

// JudgeSleep asks the active sleep policy; an error keeps the app awake, never stops it.
func JudgeSleep(ctx context.Context, f api.SleepFacts) api.SleepVerdict {
	// ref: bc8b91529920
	v, err := Get().Sleep.DecideSleep(ctx, f)
	if err != nil {
		return api.SleepVerdict{Reason: "decision engine unavailable; keeping the app awake"}
	}
	return v
}
