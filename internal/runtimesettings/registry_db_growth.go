package runtimesettings

import (
	"context"
	"time"
)

// Keys for the table and index growth history.
const (
	KeyDBGrowthInterval   = "databases.growth_interval_minutes"
	KeyDBGrowthRetention  = "databases.growth_retention_days"
	KeyDBGrowthMaxObjects = "databases.growth_max_objects"
	KeyDBGrowthMaxDBs     = "databases.growth_max_databases"
	KeyDBGrowthTimeout    = "databases.growth_timeout_seconds"
)

func init() {
	registerLimit(Definition{
		Key: KeyDBGrowthInterval, Category: CategoryObservability, Default: "360", Env: "APP_DB_GROWTH_INTERVAL_MINUTES", Apply: ApplyLive,
		Title:       "Growth history interval",
		Description: "Minutes between table and index size samples for running Postgres and MySQL databases, from 5 to 10080. A saved change applies after the current wait.",
	}, 5, 10080)
	registerLimit(Definition{
		Key: KeyDBGrowthRetention, Category: CategoryObservability, Default: "90", Env: "APP_DB_GROWTH_RETENTION_DAYS", Apply: ApplyLive,
		Title:       "Growth history retention",
		Description: "Days of table and index size history kept, from 1 to 3650. Older samples are deleted after the next pass.",
	}, 1, 3650)
	registerLimit(Definition{
		Key: KeyDBGrowthMaxObjects, Category: CategoryObservability, Default: "300", Env: "APP_DB_GROWTH_MAX_OBJECTS", Apply: ApplyLive,
		Title:       "Growth history objects per database",
		Description: "Most tables and indexes recorded per sample, largest first, from 10 to 5000. A saved change applies on the next pass.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyDBGrowthMaxDBs, Category: CategoryObservability, Default: "20", Env: "APP_DB_GROWTH_MAX_DATABASES", Apply: ApplyLive,
		Title:       "Growth history databases per pass",
		Description: "Most databases sampled in one pass, from 1 to 500. A saved change applies on the next pass.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyDBGrowthTimeout, Category: CategoryObservability, Default: "20", Env: "APP_DB_GROWTH_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Growth history query timeout",
		Description: "Seconds one size query may run before it is cancelled, from 1 to 300. A saved change applies on the next pass.",
	}, 1, 300)
}

// DBGrowthSettings are the growth history's live values.
type DBGrowthSettings struct {
	Interval     time.Duration
	Retention    time.Duration
	MaxObjects   int
	MaxDatabases int
	Timeout      time.Duration
}

// DBGrowth reads every growth history setting.
func (s *Service) DBGrowth(ctx context.Context) DBGrowthSettings {
	return DBGrowthSettings{
		Interval:     time.Duration(s.Limit(ctx, KeyDBGrowthInterval)) * time.Minute,
		Retention:    time.Duration(s.Limit(ctx, KeyDBGrowthRetention)) * 24 * time.Hour,
		MaxObjects:   s.Limit(ctx, KeyDBGrowthMaxObjects),
		MaxDatabases: s.Limit(ctx, KeyDBGrowthMaxDBs),
		Timeout:      time.Duration(s.Limit(ctx, KeyDBGrowthTimeout)) * time.Second,
	}
}
