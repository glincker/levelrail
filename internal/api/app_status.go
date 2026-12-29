package api

import (
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/reconcile"
)

// Mirrors web/src/lib/appStatus.ts summarizeAppStatus, so the labels and variants must be kept in sync.
type appStatusSummary struct {
	Label   string `json:"label"`
	Variant string `json:"variant"`
	// Reason and Message come from the first failing condition so list rows can say why.
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Hint is the next step for a database that crash loops, omitted otherwise.
	Hint string `json:"hint,omitempty"`
	// Cause, Fix and FixTarget name the failure and the app page that fixes it, set on app list and app detail only.
	Cause     string `json:"cause,omitempty"`
	Fix       string `json:"fix,omitempty"`
	FixTarget string `json:"fix_target,omitempty"`
}

// withCause adds the plain cause and fix for a failing app.
func withCause(s appStatusSummary) appStatusSummary {
	if s.Variant != "destructive" {
		return s
	}
	c := diagnose.ForCondition(s.Reason, s.Message)
	s.Cause, s.Fix, s.FixTarget = c.Cause, c.FixLabel, c.FixTarget
	return s
}

// firstFailing prefers Ready, so a side condition (they sort ahead of it) does not hide why the app is down.
func firstFailing(conditions []reconcile.Condition) (reconcile.Condition, bool) {
	var first reconcile.Condition
	found := false
	ready := readyTrue(conditions)
	for _, c := range conditions {
		if c.Status != reconcile.ConditionFalse || isReadinessPending(c) || (ready && isIngressHint(c)) {
			continue
		}
		if c.Type == reconcile.ConditionTypeReady {
			return c, true
		}
		if !found {
			first, found = c, true
		}
	}
	return first, found
}

// Mirrors summarizeAppStatus: any False wins, then all True means healthy, a never-built app is Not deployed, otherwise still reconciling.
func summarizeAppConditions(conditions []reconcile.Condition) appStatusSummary {
	if len(conditions) == 0 {
		return appStatusSummary{Label: "No status yet", Variant: "muted"}
	}
	for _, c := range conditions {
		if c.Reason == "Suspended" || c.Reason == "RetainedDeployStopped" {
			return appStatusSummary{Label: "Stopped", Variant: "muted"}
		}
	}
	if c, ok := firstFailing(conditions); ok {
		return appStatusSummary{Label: "Attention needed", Variant: "destructive", Reason: c.Reason, Message: c.Message}
	}
	if readinessPending(conditions) {
		return appStatusSummary{Label: "Starting", Variant: "muted", Reason: readinessPendingReason}
	}
	allTrue := true
	ready := readyTrue(conditions)
	for _, c := range conditions {
		if c.Status != reconcile.ConditionTrue && !isOptionalFeatureUnconfigured(c) && (!ready || !isIngressHint(c)) {
			allTrue = false
		}
	}
	if allTrue {
		return appStatusSummary{Label: "Healthy", Variant: "success"}
	}
	if awaitingFirstBuild(conditions) {
		return appStatusSummary{Label: "Not deployed", Variant: "muted", Reason: reasonAwaitingFirstBuild, Message: notDeployedHint}
	}
	return appStatusSummary{Label: "Reconciling", Variant: "muted"}
}

// The controller holds Ready False with this reason while a started container is inside its readiness budget.
const readinessPendingReason = "ReadinessPending"

// A pending probe is a normal grace window, not a failure: it must not read as Attention needed.
func isReadinessPending(c reconcile.Condition) bool {
	return c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionFalse && c.Reason == readinessPendingReason
}

func readinessPending(conditions []reconcile.Condition) bool {
	for _, c := range conditions {
		if isReadinessPending(c) {
			return true
		}
	}
	return false
}

// The application controller reports this reason for an app whose image is still the pending placeholder.
const reasonAwaitingFirstBuild = "AwaitingFirstBuild"

const notDeployedHint = "Staged: deploy it or connect a git repo"

func awaitingFirstBuild(conditions []reconcile.Condition) bool {
	for _, c := range conditions {
		if c.Status == reconcile.ConditionUnknown && c.Reason == reasonAwaitingFirstBuild {
			return true
		}
	}
	return false
}

// A missing mesh path to a remote node is a hint while the app itself is ready and serving; the condition stays visible.
func isIngressHint(c reconcile.Condition) bool {
	return c.Type == "CrossNodeIngress" && c.Reason == "NoMeshIngressPath"
}

func readyTrue(conditions []reconcile.Condition) bool {
	for _, c := range conditions {
		if c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue {
			return true
		}
	}
	return false
}

// Without this, an unconfigured optional feature, or a side check the node could not run, stays Unknown forever and the app never leaves Reconciling.
func isOptionalFeatureUnconfigured(c reconcile.Condition) bool {
	return c.Status == reconcile.ConditionUnknown && (c.Reason == "NotConfigured" || c.Reason == "Disabled" || c.Reason == "Unverified")
}

// Batched status lives on the list endpoint only, so per-app endpoints avoid a second, drifting status representation.
type appListResource struct {
	appResource
	Status appStatusSummary `json:"status"`
	// EnvironmentName is the resolved name of appResource.EnvironmentID, empty when untagged.
	EnvironmentName string `json:"environment_name,omitempty"`
	// Description is the operator's one line summary from the app's notes.
	Description string `json:"description,omitempty"`
	// Sleep is set only for apps with sleep-when-idle on.
	Sleep *appListSleep `json:"sleep,omitempty"`
	// ManagedByStack names the stack owning this app, omitted when none.
	ManagedByStack string `json:"managed_by_stack,omitempty"`
	// Preview is the latest cached thumbnail or text card, omitted when none exists.
	Preview *previewCardResource `json:"preview,omitempty"`
	// PreviewOf is set on pull request preview apps whose parent the caller can read.
	PreviewOf *appPreviewOfResource `json:"preview_of,omitempty"`
	// Summary is a compact card payload built from already loaded data, never from new probes.
	Summary *appListSummary `json:"summary,omitempty"`
}
