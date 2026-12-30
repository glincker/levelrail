package localmode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Env names and defaults for waiting on a restarting engine.
const (
	EnvEngineWait      = "APP_DEV_ENGINE_WAIT"
	EnvEngineWaitPause = "APP_DEV_ENGINE_WAIT_MAX_PAUSE"

	defaultEngineWait      = 5 * time.Minute
	defaultEngineWaitPause = 15 * time.Second
	firstEnginePause       = time.Second
)

// ErrEngineGone means the engine did not come back in time.
var ErrEngineGone = errors.New("the container engine did not come back")

// EngineWait is how long to wait and the longest pause between tries.
type EngineWait struct {
	Limit, MaxPause, firstPause time.Duration
}

// EngineWaitFromEnv reads the limits. A limit of 0 turns waiting off.
func EngineWaitFromEnv(lookupEnv func(string) (string, bool)) (EngineWait, error) {
	// ref: 2a210b60d721
	w := EngineWait{Limit: defaultEngineWait, MaxPause: defaultEngineWaitPause}
	for _, d := range []struct {
		name string
		dst  *time.Duration
	}{{EnvEngineWait, &w.Limit}, {EnvEngineWaitPause, &w.MaxPause}} {
		v, ok := lookupEnv(d.name)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		n, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil || n < 0 {
			return w, fmt.Errorf("%s: %q is not a duration", d.name, v)
		}
		*d.dst = n
	}
	return w, nil
}

// Wait pings with growing pauses until the engine answers. A cancelled ctx ends it at once.
func (w EngineWait) Wait(ctx context.Context, ping func(context.Context) error) error {
	pause := w.firstPause
	if pause <= 0 {
		pause = firstEnginePause
	}
	deadline := time.Now().Add(w.Limit)
	for {
		if !time.Now().Before(deadline) {
			return ErrEngineGone
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		if ping(ctx) == nil {
			return nil
		}
		pause = min(pause*2, max(w.MaxPause, time.Millisecond))
	}
}
