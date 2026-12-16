package builtin

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
)

// DecideSleep is the server's own rule: stop an app once it has been idle for its whole window.
func (engine) DecideSleep(_ context.Context, f api.SleepFacts) (api.SleepVerdict, error) {
	// ref: 58dfd053e904
	if f.IdleSecs >= f.WindowSecs {
		return api.SleepVerdict{Sleep: true, Reason: "idle for the whole window"}, nil
	}
	return api.SleepVerdict{Reason: "recent use"}, nil
}
