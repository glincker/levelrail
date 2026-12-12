package alerting

import "time"

// UPSSource reports the power state. known is false while the UPS cannot be read.
type UPSSource interface {
	UPSPower() (onBattery, known bool, detail string)
}

// EvaluateUPSOnBattery fires while the UPS is on battery; an unreadable UPS leaves the state as it was.
func EvaluateUPSOnBattery(src UPSSource, r Rule, now time.Time) (Rule, string) {
	// ref: 5a36898d6b20
	next := r
	next.LastEvaluatedAt = &now
	onBattery, known, detail := src.UPSPower()
	if !known {
		return next, ""
	}
	return advanceState(next, r, onBattery, r.ForDuration, now), detail
}
