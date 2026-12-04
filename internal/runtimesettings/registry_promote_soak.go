package runtimesettings

import (
	"errors"
	"strings"
	"time"
)

// KeyPromoteMinHealthy is how long a source app must stay healthy and unchanged before promotion.
const KeyPromoteMinHealthy = "deploys.promote_min_healthy"

func init() {
	// ref: 0fd3e055490d
	Register(Definition{
		Key: KeyPromoteMinHealthy, Category: CategoryDeploys, Kind: KindString, Default: "0s",
		Env: "APP_PROMOTE_MIN_HEALTHY_DURATION", Apply: ApplyLive,
		CheckValue:  checkNonNegativeDuration,
		Title:       "Promotion soak: minimum healthy time",
		Description: "How long the source app must stay healthy with no change before it can be promoted, such as 30m. 0s turns the gate off. A deploy, a config change or a health status change restarts the clock. A caller can override one promotion explicitly, which is audited.",
	})
}

func checkNonNegativeDuration(canonical string) error {
	if d, err := time.ParseDuration(strings.TrimSpace(canonical)); err != nil || d < 0 {
		return errors.New("value must be a duration such as 30m, or 0s to turn it off")
	}
	return nil
}
