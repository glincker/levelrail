package reconcile

import "github.com/glincker/levelrail/internal/docker"

// WithCPULimitCondition notes on a ready result that its CPU limit is not a hard
// cap. Status is True so a serving workload never reads as unhealthy.
func WithCPULimitCondition(res Result, support docker.CPULimitSupport) Result {
	message := support.Message()
	if message == "" {
		return res
	}
	reason := ReasonCPUShares
	if support == docker.CPULimitNone {
		reason = ReasonCPUNotEnforced
	}
	for _, c := range res.Conditions {
		if c.Type == ConditionTypeReady && c.Status == ConditionTrue {
			res.Conditions = append(res.Conditions, Condition{
				Type: ConditionTypeCPULimit, Status: ConditionTrue, Reason: reason, Message: message,
			})
			break
		}
	}
	return res
}

// The condition and reasons the dashboard matches to warn about CPU limits.
const (
	ConditionTypeCPULimit = "CPULimit"
	ReasonCPUShares       = "CPUSharesOnly"
	ReasonCPUNotEnforced  = "CPULimitNotEnforced"
)
