package api

import (
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Setting keys for elastic build runners. All apply live; env only seeds the default.
const (
	KeyElasticRunnersEnabled     = "build_runners.elastic.enabled"
	KeyElasticRunnersDryRun      = "build_runners.elastic.dry_run"
	KeyElasticRunnersMax         = "build_runners.elastic.max_runners"
	KeyElasticRunnersMaxUSD      = "build_runners.elastic.max_monthly_usd"
	KeyElasticRunnersIdleTTL     = "build_runners.elastic.idle_ttl_seconds"
	KeyElasticRunnersMaxWait     = "build_runners.elastic.max_wait_seconds"
	KeyElasticRunnersQueueWait   = "build_runners.elastic.queue_wait_threshold_seconds"
	KeyElasticRunnersRegions     = "build_runners.elastic.allowed_regions"
	KeyElasticRunnersSizes       = "build_runners.elastic.allowed_sizes"
	KeyElasticRunnersAccountID   = "build_runners.elastic.account_id"
	KeyElasticRunnersInterval    = "build_runners.elastic.interval_seconds"
	KeyElasticRunnersOrphanAge   = "build_runners.elastic.orphan_age_seconds"
	KeyElasticRunnersBackoffMax  = "build_runners.elastic.backoff_max_seconds"
	KeyElasticRunnersControlAddr = "build_runners.elastic.control_plane_addr"
	elasticRunnersMaxCount       = 100
	elasticRunnersMaxUSDCeil     = 1000000
	elasticRunnersMaxSecondsCeil = 86400
)

func elasticIntCheck(lo, hi int) func(string) error {
	return func(canonical string) error {
		if n, err := strconv.Atoi(canonical); err != nil || n < lo || n > hi {
			return fmt.Errorf("value must be between %d and %d", lo, hi)
		}
		return nil
	}
}

func init() {
	cat := runtimesettings.CategoryDeploys
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersEnabled, Category: cat, Kind: runtimesettings.KindBool, Default: "false",
		Env: "APP_BUILD_RUNNERS_ELASTIC_ENABLED", Apply: runtimesettings.ApplyLive,
		Title:       "Elastic build runners",
		Description: "Let the control plane plan short lived build runners on one connected cloud account when builds need a platform or wait too long. Off by default. With dry run on it only previews.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersDryRun, Category: cat, Kind: runtimesettings.KindBool, Default: "true",
		Env: "APP_BUILD_RUNNERS_ELASTIC_DRY_RUN", Apply: runtimesettings.ApplyLive,
		Title:       "Elastic build runners: dry run",
		Description: "When on, elastic runners are only planned and previewed, never created or destroyed. Turn off only after the preview looks right.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersMax, Category: cat, Kind: runtimesettings.KindInt, Default: "1",
		Env: "APP_BUILD_RUNNERS_ELASTIC_MAX_RUNNERS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(0, elasticRunnersMaxCount),
		Title:       "Elastic build runners: max runners",
		Description: "Most elastic runners that may exist at once, live or being created. 0 refuses every create.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersMaxUSD, Category: cat, Kind: runtimesettings.KindInt, Default: "0",
		Env: "APP_BUILD_RUNNERS_ELASTIC_MAX_MONTHLY_USD", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(0, elasticRunnersMaxUSDCeil),
		Title:       "Elastic build runners: monthly budget (USD)",
		Description: "Whole USD that elastic runners may cost in a month, from listed prices. 0 refuses every create.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersIdleTTL, Category: cat, Kind: runtimesettings.KindInt, Default: "900",
		Env: "APP_BUILD_RUNNERS_ELASTIC_IDLE_TTL_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(60, elasticRunnersMaxSecondsCeil),
		Title:       "Elastic build runners: idle limit (seconds)",
		Description: "How long an elastic runner may sit without a build before it is destroyed, from 60 to 86400.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersMaxWait, Category: cat, Kind: runtimesettings.KindInt, Default: "600",
		Env: "APP_BUILD_RUNNERS_ELASTIC_MAX_WAIT_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(10, elasticRunnersMaxSecondsCeil),
		Title:       "Elastic build runners: max wait (seconds)",
		Description: "How long a build that needs a missing platform waits for a new runner before it falls back as it does today.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersQueueWait, Category: cat, Kind: runtimesettings.KindInt, Default: "180",
		Env: "APP_BUILD_RUNNERS_ELASTIC_QUEUE_WAIT_THRESHOLD_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(10, elasticRunnersMaxSecondsCeil),
		Title:       "Elastic build runners: queue wait threshold (seconds)",
		Description: "How long the oldest build may wait in the queue before it counts as demand for a new runner.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersRegions, Category: cat, Kind: runtimesettings.KindStringList, Default: "",
		Env: "APP_BUILD_RUNNERS_ELASTIC_ALLOWED_REGIONS", Apply: runtimesettings.ApplyLive,
		Title:       "Elastic build runners: allowed regions",
		Description: "Regions elastic runners may be created in; the first is used. Empty refuses every create.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersSizes, Category: cat, Kind: runtimesettings.KindStringList, Default: "",
		Env: "APP_BUILD_RUNNERS_ELASTIC_ALLOWED_SIZES", Apply: runtimesettings.ApplyLive,
		CheckItem: func(item string) error {
			_, err := buildrunners.ParseSizeMap([]string{item})
			return err
		},
		Title:       "Elastic build runners: allowed sizes",
		Description: "One size per platform as os/arch=size, for example linux/arm64=VM.Standard.A1.Flex. A platform with no entry never gets a runner. Empty refuses every create.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersAccountID, Category: cat, Kind: runtimesettings.KindString, Default: "",
		Env: "APP_BUILD_RUNNERS_ELASTIC_ACCOUNT_ID", Apply: runtimesettings.ApplyLive,
		Title:       "Elastic build runners: cloud account",
		Description: "ID of the one connected cloud account elastic runners are created in. Empty keeps the module idle.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersInterval, Category: cat, Kind: runtimesettings.KindInt, Default: "60",
		Env: "APP_BUILD_RUNNERS_ELASTIC_INTERVAL_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(10, 3600),
		Title:       "Elastic build runners: check interval (seconds)",
		Description: "How often the worker looks at build demand and idle runners, from 10 to 3600.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersOrphanAge, Category: cat, Kind: runtimesettings.KindInt, Default: "1800",
		Env: "APP_BUILD_RUNNERS_ELASTIC_ORPHAN_AGE_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(60, elasticRunnersMaxSecondsCeil),
		Title:       "Elastic build runners: orphan age (seconds)",
		Description: "How old an orphaned elastic runner must be before the worker destroys it. Younger orphans are only reported.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersBackoffMax, Category: cat, Kind: runtimesettings.KindInt, Default: "900",
		Env: "APP_BUILD_RUNNERS_ELASTIC_BACKOFF_MAX_SECONDS", Apply: runtimesettings.ApplyLive,
		CheckValue:  elasticIntCheck(10, elasticRunnersMaxSecondsCeil),
		Title:       "Elastic build runners: provider error backoff cap (seconds)",
		Description: "Longest pause the worker takes after repeated provider errors before it tries again.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyElasticRunnersControlAddr, Category: cat, Kind: runtimesettings.KindString, Default: "",
		Env: "APP_BUILD_RUNNERS_ELASTIC_CONTROL_PLANE_ADDR", Apply: runtimesettings.ApplyLive,
		Title:       "Elastic build runners: control plane address",
		Description: "host:port that new runners dial to enroll. Empty refuses every create.",
	})
}
