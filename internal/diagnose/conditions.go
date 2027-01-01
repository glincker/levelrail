package diagnose

import (
	"strings"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/kit/untrusted"
)

// App pages a condition fix opens, as paths under /apps/<name>/.
const (
	TargetOverview    = "overview"
	TargetEnvironment = "environment"
	TargetDeploys     = "deploys"
	TargetHealth      = "health"
	TargetVolumes     = "volumes"
	TargetNetwork     = "network"
	TargetContainers  = "containers"
	TargetLogs        = "logs"
)

// ReasonHealthCheckFailing names a failing liveness probe, which has no reconcile condition of its own.
const ReasonHealthCheckFailing = "HealthCheckFailing"

// maxBriefLen bounds condition text that reaches lists and alerts.
const maxBriefLen = 160

// ConditionCause names why a condition failed and where to fix it.
type ConditionCause struct {
	Cause     string
	FixLabel  string
	FixTarget string
}

var conditionCauses = map[string]ConditionCause{
	"ImagePullFailed":        {"the image could not be pulled", "Check the image and tag", TargetOverview},
	"ImageNotFound":          {"the image or tag does not exist", "Fix the image or tag", TargetOverview},
	"RegistryAuthDenied":     {"the registry refused the credentials", "Update the registry credential", TargetOverview},
	"PlatformMismatch":       {"the image does not match the server CPU", "Pick a matching image", TargetOverview},
	"CrashLoopBackOff":       {"the container keeps crashing", "Find the crash cause", TargetOverview},
	"RequiredSecretMissing":  {"a required secret is not set", "Set the secret", TargetEnvironment},
	"SecretResolveFailed":    {"a secret could not be read", "Check the secrets", TargetEnvironment},
	"VolumeNotWritable":      {"a volume is not writable", "Fix the volume", TargetVolumes},
	"ReleaseCommandFailed":   {"the release command failed", "Read the deploy log", TargetDeploys},
	"PostDeployHookFailed":   {"the post-deploy hook failed", "Read the deploy log", TargetDeploys},
	"InitContainerFailed":    {"an init container failed", "Check the containers", TargetContainers},
	"SidecarFailed":          {"a sidecar failed", "Check the containers", TargetContainers},
	"DependencyFailed":       {"a service it depends on failed", "Check the dependency", TargetOverview},
	"DependencyTimeout":      {"a service it depends on did not become ready", "Check the dependency", TargetOverview},
	"PinnedPortNotPublished": {"the pinned host port could not be published", "Change the port", TargetNetwork},
	"NetworkPoolExhausted":   {"Docker has no free network subnets", "Free up networks", TargetOverview},
	"NodeOffline":            {"its server is offline", "Check the server", TargetOverview},
	"PolicyApplyFailed":      {"a network policy could not be applied", "Check the network policy", TargetNetwork},
	ReasonHealthCheckFailing: {"the health check is failing", "Check the health check path and logs", TargetHealth},
}

// SecretFilesHostCause and SecretFilesHostFix explain file delivery asked of a host that cannot do it.
const (
	SecretFilesHostCause = "No container was created: file delivery of secrets needs a Linux host."
	SecretFilesHostFix   = "Set the secret to be delivered as an environment variable (apps secrets delivery <app> <KEY> --file=false) and restart, or run Levelrail on a Linux host."
)

// NeedsLinuxHost reports whether text is the refusal to deliver secret files off Linux.
func NeedsLinuxHost(text string) bool {
	return strings.Contains(strings.ToLower(text), "file delivery of secrets needs a linux host")
}

// ApplySecretFilesHost makes that refusal the only cause, so no log or volume guess competes with it.
func ApplySecretFilesHost(res Result, in Input) (Result, bool) {
	var sig Signal
	switch {
	case in.Attempt != nil && in.Attempt.Status == "failed":
		sig = Signal{Source: "deploy_attempt.error", Excerpt: in.Attempt.Error}
	default:
		for _, c := range in.Conditions {
			if NeedsLinuxHost(c.Message) {
				sig = Signal{Source: "condition:" + c.Type + "." + c.Reason, Excerpt: c.Message}
				break
			}
		}
	}
	if !NeedsLinuxHost(sig.Excerpt) {
		return res, false
	}
	sig.Excerpt = Brief(sig.Excerpt)
	return Result{Explanation: SecretFilesHostCause, Suggestion: SecretFilesHostFix, Confidence: ConfidenceHigh, MatchedSignals: []Signal{sig}}, true
}

// RefineReason narrows a generic create failure that was really an image pull.
func RefineReason(reason, message string) string {
	if reason == "CreateFailed" && strings.Contains(message, "docker: pull image") {
		return reconcile.PullReason(message)
	}
	return reason
}

// ForCondition looks up a failed condition; an unknown reason falls back to its name and first message line.
func ForCondition(reason, message string) ConditionCause {
	// ref: 0cd44ed3652a
	reason = RefineReason(reason, message)
	if c, ok := conditionCauses[reason]; ok {
		return c
	}
	if reason == "CreateFailed" {
		cause := "the container could not be created"
		if line := Brief(message); line != "" {
			cause += ": " + line
		}
		return ConditionCause{Cause: cause, FixLabel: "Fix the cause, then restart", FixTarget: TargetOverview}
	}
	cause := reason
	if line := Brief(message); line != "" {
		cause = strings.TrimPrefix(reason+": "+line, ": ")
	}
	if cause == "" {
		cause = "a condition is failing"
	}
	return ConditionCause{Cause: cause, FixLabel: "Open the app", FixTarget: TargetOverview}
}

// Brief is the first line of message, redacted and capped.
func Brief(message string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	line = untrusted.Redact(untrusted.Clean(strings.TrimSpace(line)))
	if r := []rune(line); len(r) > maxBriefLen {
		return string(r[:maxBriefLen]) + "..."
	}
	return line
}

// AlertCause names why an unhealthy app is down, preferring Ready. Condition messages are left out because the result leaves the server.
func AlertCause(conditions []reconcile.Condition, noReason bool) (cause, fix string) {
	reason := ""
	for _, c := range conditions {
		if c.Status != reconcile.ConditionFalse {
			continue
		}
		if c.Type == reconcile.ConditionTypeReady {
			reason = RefineReason(c.Reason, c.Message)
			break
		}
		if reason == "" {
			reason = RefineReason(c.Reason, c.Message)
		}
	}
	if reason == "" && noReason {
		reason = ReasonHealthCheckFailing
	}
	if reason == "" {
		return "", ""
	}
	found := ForCondition(reason, "")
	return found.Cause, found.FixLabel
}
