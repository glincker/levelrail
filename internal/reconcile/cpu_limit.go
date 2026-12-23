package reconcile

// WithCPUWeightCondition notes on a ready result that its CPU limit is only a
// weight. Status is True so a serving workload never reads as unhealthy.
func WithCPUWeightCondition(res Result, message string) Result {
	for _, c := range res.Conditions {
		if c.Type == ConditionTypeReady && c.Status == ConditionTrue {
			res.Conditions = append(res.Conditions, Condition{
				Type: ConditionTypeCPULimit, Status: ConditionTrue, Reason: ReasonCPUShares, Message: message,
			})
			break
		}
	}
	return res
}

// The condition and reason the dashboard matches to warn about CPU limits.
const (
	ConditionTypeCPULimit = "CPULimit"
	ReasonCPUShares       = "CPUSharesOnly"
)
