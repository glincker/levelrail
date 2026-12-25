package runtimesettings

import (
	"context"
	"time"
)

// KeyDeployOfflineWaitHours bounds how long a deploy waits for an offline server.
const KeyDeployOfflineWaitHours = "deploy.offline_wait_hours"

func init() {
	// ref: 55b434d1ddd6
	Register(Definition{
		Key: KeyDeployOfflineWaitHours, Category: CategoryDeploys, Kind: KindInt, Default: "72",
		Env: "APP_DEPLOY_OFFLINE_WAIT_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 720),
		Title:       "Hours a deploy waits for an offline server",
		Description: "A deploy to a server that is offline waits and runs when the server is back. After this many hours it is marked failed instead of running late. From 1 to 720. A changed value applies to deploys that start waiting after it.",
	})
}

// DeployOfflineWait returns the live time a deploy may wait for its server.
func (s *Service) DeployOfflineWait(ctx context.Context) time.Duration {
	return time.Duration(s.Int(ctx, KeyDeployOfflineWaitHours)) * time.Hour
}
