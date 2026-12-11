package reconcile

import (
	"strings"
	"time"
)

// ConditionStatus mirrors Kubernetes' tri-state convention deliberately:
// "Unknown" is a real, distinct state from "False": a controller that
// hasn't finished its first reconcile yet is not the same as one that has
// confirmed failure.
type ConditionStatus string

// The three values a Condition's Status can hold.
const (
	ConditionTrue    ConditionStatus = "True"
	ConditionFalse   ConditionStatus = "False"
	ConditionUnknown ConditionStatus = "Unknown"
)

// ConditionTypeReady is the one Condition.Type every controller in this
// codebase reports and every consumer reads back.
const ConditionTypeReady = "Ready"

// Condition is a single named status a controller reports after each
// reconcile, always with a machine-readable Reason: every reconcile
// emits a status condition with a reason string.
type Condition struct {
	Type               string
	Status             ConditionStatus
	Reason             string
	Message            string
	LastTransitionTime time.Time
}

// Result is what a Controller returns from one Reconcile call.
type Result struct {
	Conditions []Condition
	// RequeueAfter asks the engine for another pass of this controller
	// sooner than the next resync; repeated requests back off.
	RequeueAfter time.Duration
	// KeyOnly makes RequeueAfter a fixed delay that re-runs only this
	// controller on the keyed pool, without backoff or a full pass.
	KeyOnly bool
}

// PullReason sorts an image pull error into the condition reason that names it.
func PullReason(message string) string {
	m := strings.ToLower(message)
	switch {
	case strings.Contains(m, "no matching manifest"):
		return "PlatformMismatch"
	case strings.Contains(m, "unauthorized"), strings.Contains(m, "denied"), strings.Contains(m, "authentication required"), strings.Contains(m, "no basic auth"):
		return "RegistryAuthDenied"
	case strings.Contains(m, "manifest unknown"), strings.Contains(m, "not found"):
		return "ImageNotFound"
	}
	return "ImagePullFailed"
}
