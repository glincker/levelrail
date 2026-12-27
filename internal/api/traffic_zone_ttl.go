package api

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// KeyTrafficZoneStateTTL is how long a DNS zone listing counts toward zones_not_delegated.
const KeyTrafficZoneStateTTL = "traffic.zone_state_ttl"

const (
	envTrafficZoneStateTTL     = "APP_TRAFFIC_ZONE_STATE_TTL"
	defaultTrafficZoneStateTTL = 24 * time.Hour
	minTrafficZoneStateTTL     = time.Minute
	maxTrafficZoneStateTTL     = 30 * 24 * time.Hour
)

func init() {
	// ref: 124174aa1a0c
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyTrafficZoneStateTTL, Category: runtimesettings.CategoryObservability, Kind: runtimesettings.KindDuration,
		Default: defaultTrafficZoneStateTTL.String(), Env: envTrafficZoneStateTTL, Apply: runtimesettings.ApplyLive,
		CheckValue: func(canonical string) error {
			if d, err := time.ParseDuration(canonical); err != nil || d < minTrafficZoneStateTTL || d > maxTrafficZoneStateTTL {
				return fmt.Errorf("value must be a duration between %s and %s", minTrafficZoneStateTTL, maxTrafficZoneStateTTL)
			}
			return nil
		},
		Title:       "DNS zone state lifetime",
		Description: "How long the last DNS zones listing counts toward the zones not delegated figure in the traffic summary, from 1m to 720h. Read on every summary.",
	})
}

func (rt *Router) trafficZoneStateTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings != nil {
		if d := rt.runtimeSettings.Duration(ctx, KeyTrafficZoneStateTTL); d > 0 {
			return d
		}
	}
	return defaultTrafficZoneStateTTL
}
