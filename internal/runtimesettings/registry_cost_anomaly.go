package runtimesettings

// Keys for the cost anomaly alert.
const (
	KeyCostsAnomalyMultiplier   = "costs.anomaly_multiplier"
	KeyCostsAnomalyMinAmount    = "costs.anomaly_min_amount"
	KeyCostsAnomalyBaselineDays = "costs.anomaly_baseline_days"
)

func init() {
	// ref: a3e7f4ad9532
	Register(Definition{
		Key: KeyCostsAnomalyMultiplier, Category: CategoryObservability, Kind: KindString, Default: "3",
		Env: "APP_COSTS_ANOMALY_MULTIPLIER", Apply: ApplyLive, CheckValue: floatRangeCheck(0, 1000, false),
		Title:       "Flag a daily cost this many times the usual",
		Description: "An app, or the total, whose cost today is at least this many times its median over the baseline days raises a cost_anomaly alert. 0 turns the check off.",
	})
	Register(Definition{
		Key: KeyCostsAnomalyMinAmount, Category: CategoryObservability, Kind: KindString, Default: "5",
		Env: "APP_COSTS_ANOMALY_MIN_AMOUNT", Apply: ApplyLive, CheckValue: floatRangeCheck(0, 1000000, false),
		Title:       "Smallest daily cost worth a cost anomaly alert",
		Description: "A daily cost below this amount, in the cost currency, never raises a cost_anomaly alert, however large the jump looks.",
	})
	Register(Definition{
		Key: KeyCostsAnomalyBaselineDays, Category: CategoryObservability, Kind: KindInt, Default: "14",
		Env: "APP_COSTS_ANOMALY_BASELINE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(3, 90),
		Title:       "Days used for the usual daily cost",
		Description: "How many days before today set the median daily cost the anomaly alert compares against. A series needs at least 3 earlier days of history.",
	})
}
