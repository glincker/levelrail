package runtimesettings

import (
	"context"
	"time"
)

// Keys for pausing requests while a deploy has no release running.
const (
	KeyDeployHoldSeconds     = "deploy.hold_requests_seconds"
	KeyDeployHoldMaxRequests = "deploy.hold_requests_max"
)

func init() {
	Register(Definition{
		Key: KeyDeployHoldSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "30",
		Env: "APP_DEPLOY_HOLD_REQUESTS_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 90),
		Title:       "Seconds to hold requests during a stop-first deploy",
		Description: "When a deploy must stop the old release before the new one starts (a writable volume, a fixed host port or the recreate strategy), visitors wait for the new release for up to this many seconds instead of getting an error page. The time counts from when the old release begins to stop. From 0 to 90; 0 turns holding off.",
	})
	Register(Definition{
		Key: KeyDeployHoldMaxRequests, Category: CategoryDeploys, Kind: KindInt, Default: "200",
		Env: "APP_DEPLOY_HOLD_REQUESTS_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(1, 5000),
		Title:       "Held requests per app",
		Description: "The most requests one app may keep waiting during a stop-first deploy, from 1 to 5000. Requests above it get the unavailable page at once.",
	})
}

// DeployHold returns the live pause bounds; a zero window means off.
func (s *Service) DeployHold(ctx context.Context) (window time.Duration, limit int) {
	return time.Duration(s.Int(ctx, KeyDeployHoldSeconds)) * time.Second, s.Int(ctx, KeyDeployHoldMaxRequests)
}
