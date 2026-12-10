package runtimesettings

import (
	"context"
	"time"
)

// KeyClickHouseExplorerCheckSeconds is how often a healthy explorer login is checked again.
const KeyClickHouseExplorerCheckSeconds = "databases.clickhouse_explorer_check_seconds"

func init() {
	// ref: 7634c0c2031c
	registerLimit(Definition{
		Key: KeyClickHouseExplorerCheckSeconds, Category: CategoryDeploys, Default: "600", Env: "APP_CLICKHOUSE_EXPLORER_CHECK_SECONDS", Apply: ApplyLive,
		Title:       "ClickHouse explorer user check",
		Description: "Seconds between checks of the read-only ClickHouse explorer user. A restart, new container, password or console limit change checks at once. From 30 to 86400.",
	}, 30, 86400)
}

// ClickHouseExplorerCheckEvery returns the live interval; a nil service serves env then the default.
func (s *Service) ClickHouseExplorerCheckEvery(ctx context.Context) time.Duration {
	return time.Duration(s.Limit(ctx, KeyClickHouseExplorerCheckSeconds)) * time.Second
}
