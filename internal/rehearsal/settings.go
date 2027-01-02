package rehearsal

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Runtime setting keys of a traffic rehearsal.
const (
	KeyIgnoreKeys  = "deploy.rehearsal_ignore_keys"
	KeySlowPercent = "deploy.rehearsal_slow_percent"
	KeySlowFloorMs = "deploy.rehearsal_slow_floor_ms"
)

func init() {
	// ref: abab1c6ad700
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyIgnoreKeys, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindStringList,
		Default: "", Env: "APP_DEPLOY_REHEARSAL_IGNORE_KEYS", Apply: runtimesettings.ApplyLive,
		Title:       "Rehearsal ignored JSON keys",
		Description: "JSON key names, or paths starting with $, left out when a rehearsal compares response shapes.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeySlowPercent, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "200", Env: "APP_DEPLOY_REHEARSAL_SLOW_PERCENT", Apply: runtimesettings.ApplyLive,
		CheckValue:  between(101, 10000),
		Title:       "Rehearsal slow threshold",
		Description: "A new release is slower when it takes this percent of the old response time or more.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeySlowFloorMs, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "100", Env: "APP_DEPLOY_REHEARSAL_SLOW_FLOOR_MS", Apply: runtimesettings.ApplyLive,
		CheckValue:  between(0, 60000),
		Title:       "Rehearsal slow floor",
		Description: "Extra milliseconds a response must also take before a rehearsal calls it slower.",
	})
}

func between(lo, hi int) func(string) error {
	return func(canonical string) error {
		if n, err := strconv.Atoi(canonical); err != nil || n < lo || n > hi {
			return fmt.Errorf("value must be between %d and %d", lo, hi)
		}
		return nil
	}
}

// Options bounds one rehearsal.
type Options struct {
	MaxRequests int
	IgnoreKeys  []string
	SlowPercent int
	SlowFloor   time.Duration
}

// DefaultOptions matches the defaults of the settings above.
func DefaultOptions() Options {
	return Options{MaxRequests: 20, SlowPercent: 200, SlowFloor: 100 * time.Millisecond}
}

// OptionsFrom reads the live settings. maxRequests is the caller's replay size, 0 for the default.
func OptionsFrom(ctx context.Context, s *runtimesettings.Service, maxRequests int) Options {
	o := DefaultOptions()
	if maxRequests > 0 {
		o.MaxRequests = maxRequests
	}
	if s != nil {
		o.IgnoreKeys = s.List(ctx, KeyIgnoreKeys)
		o.SlowPercent = s.Int(ctx, KeySlowPercent)
		o.SlowFloor = time.Duration(s.Int(ctx, KeySlowFloorMs)) * time.Millisecond
	}
	return o
}
