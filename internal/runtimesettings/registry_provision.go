package runtimesettings

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Cloud server provisioning guards. Env values only seed the defaults.
const (
	KeyProvisionMaxServers        = "provision.max_servers"
	KeyProvisionMaxMonthlyPrice   = "provision.max_monthly_price_usd"
	KeyProvisionAllowUnknownPrice = "provision.allow_unknown_price"
	KeyProvisionEURToUSDRate      = "provision.eur_to_usd_rate"
	KeyProvisionEnrollTimeout     = "provision.enroll_timeout"
	KeyProvisionBudgetWarnPercent = "provision.budget_warn_percent"
	KeyProvisionMaxCreatesPerHour = "provision.max_creates_per_hour"
	KeyProvisionBudgetMaxValue    = "provision.budget_max_value"
	KeyProvisionIdempotencyHours  = "provision.idempotency_retention_hours"
	provisionMaxServersCeil       = 1000
	provisionMaxCreatesCeil       = 10000
)

// decimalCheck accepts a non-negative decimal, or empty when allowEmpty.
func decimalCheck(allowEmpty bool) func(string) error {
	return func(v string) error {
		v = strings.TrimSpace(v)
		if v == "" && allowEmpty {
			return nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 1e6 {
			return fmt.Errorf("value must be a decimal number from 0 to 1000000")
		}
		return nil
	}
}

func init() {
	cat := CategoryExperimental
	registerLimit(Definition{
		Key: KeyProvisionMaxServers, Category: cat, Default: "1", Env: "APP_PROVISION_MAX_SERVERS", Apply: ApplyLive,
		Title:       "Cloud servers: most at once",
		Description: "Most provisioned cloud servers that may exist at once. New provisions beyond this are refused before any provider call.",
	}, 1, provisionMaxServersCeil)
	Register(Definition{
		Key: KeyProvisionMaxMonthlyPrice, Category: cat, Kind: KindString, Default: "25", Env: "APP_PROVISION_MAX_MONTHLY_PRICE_USD", Apply: ApplyLive,
		CheckValue:  decimalCheck(true),
		Title:       "Cloud servers: monthly price cap (USD)",
		Description: "Refuses a provision whose listed monthly price is above this many US dollars. Empty means no cap.",
	})
	Register(Definition{
		Key: KeyProvisionAllowUnknownPrice, Category: cat, Kind: KindBool, Default: "false", Env: "APP_PROVISION_ALLOW_UNKNOWN_PRICE", Apply: ApplyLive,
		Risk:        RiskWeakensSecurity,
		Title:       "Cloud servers: allow unpriced sizes",
		Description: "Lets a provision proceed when the provider lists no price or an unsupported currency, which skips the price cap.",
	})
	Register(Definition{
		Key: KeyProvisionEURToUSDRate, Category: cat, Kind: KindString, Default: "1.10", Env: "APP_PROVISION_EUR_TO_USD_RATE", Apply: ApplyLive,
		CheckValue:  decimalCheck(false),
		Title:       "Cloud servers: EUR to USD rate",
		Description: "Rate used to compare EUR-priced sizes against the USD price cap.",
	})
	Register(Definition{
		Key: KeyProvisionEnrollTimeout, Category: cat, Kind: KindDuration, Default: "20m", Env: "APP_NODE_PROVISION_TIMEOUT", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Cloud servers: enroll timeout",
		Description: "How long a provisioned server may take to enroll before it is failed and deleted, from 1m to 24h.",
	})
	registerLimit(Definition{
		Key: KeyProvisionBudgetWarnPercent, Category: cat, Default: "80", Env: "APP_PROVISION_BUDGET_WARN_PERCENT", Apply: ApplyLive,
		Title:       "Spend budgets: default warning percent",
		Description: "Share of a spend budget that marks it as warning when the budget sets no threshold of its own, from 1 to 100.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyProvisionMaxCreatesPerHour, Category: cat, Default: "10", Env: "APP_PROVISION_MAX_CREATES_PER_HOUR", Apply: ApplyLive,
		Title:       "Cloud servers: most creates per hour",
		Description: "Most cloud server creates across all providers in the last hour once a spend budget applies. Refuses further creates so a loop cannot burst.",
	}, 1, provisionMaxCreatesCeil)
	registerLimit(Definition{
		Key: KeyProvisionIdempotencyHours, Category: cat, Default: "24", Env: "APP_PROVISION_IDEMPOTENCY_RETENTION_HOURS", Apply: ApplyLive,
		Title:       "Idempotency keys: retention in hours",
		Description: "How long a retried request with the same Idempotency-Key replays the first answer or is held as in progress, from 1 to 720 hours.",
	}, 1, 720)
	Register(Definition{
		Key: KeyProvisionBudgetMaxValue, Category: cat, Kind: KindString, Default: "100000", Env: "APP_PROVISION_BUDGET_MAX_VALUE", Apply: ApplyLive,
		CheckValue:  decimalCheck(false),
		Title:       "Spend budgets: highest allowed amount",
		Description: "Upper bound for any spend budget amount or per server price, a sanity check against typos.",
	})
}
