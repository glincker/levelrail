package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

// Stable machine codes for known causes; clients branch on these.
const (
	errCodeDockerUnavailable    = "docker_unavailable"
	errCodeTimeout              = "timeout"
	errCodeDiskFull             = "disk_full"
	errCodeDomainTaken          = "domain_taken"
	errCodeDatabaseBusy         = "database_busy"
	errCodeRegistryUnreachable  = "registry_unreachable"
	errCodeInternal             = "internal_error"
	errCodeBackupFolderUnusable = "backup_folder_unusable"
	errCodeOverloaded           = "overloaded"
	errCodeEnvKeyInvalid        = "env_key_invalid"
	errCodeInvalidServiceName   = "invalid_service_name"
	errCodeNameUnavailable      = "name_unavailable"
	errCodeEnvDualHome          = "env_dual_home"
	errCodeEmergencyLocked      = "emergency_locked"
	errCodeBulkConfirmRequired  = "bulk_confirm_required"
	errCodeBulkTooManyApps      = "bulk_too_many_apps"
	errCodeK8sLocalDisabled     = "k8s_local_clusters_disabled"
	errCodeK8sAgentDisabled     = "k8s_agent_disabled"
	errCodeK8sAgentImageUnset   = "k8s_agent_image_unset"
	errCodeK8sAgentOffline      = "k8s_agent_offline"
	errCodeNodeClusterAgent     = "node_cluster_agent"
	errCodeK8sEKSDisabled       = "k8s_eks_disabled"
	errCodeK8sGKEDisabled       = "k8s_gke_disabled"
	errCodeK8sAKSDisabled       = "k8s_aks_disabled"
	errCodeK8sRevisionGone      = "k8s_revision_gone"
	errCodeK8sTargetDisabled    = "k8s_app_target_disabled"
	errCodeK8sTargetRootOnly    = "k8s_app_target_root_only"
	errCodeK8sTargetCluster     = "k8s_app_target_cluster_unknown"
	errCodeK8sTargetNotReady    = "k8s_app_target_cluster_not_connected"
	errCodeK8sTargetUnsupport   = "k8s_app_target_unsupported"
	errCodeK8sTargetImmutable   = "k8s_app_target_immutable"
	errCodeOrgBannerInvalid     = "org_banner_invalid"
	errCodeOrgAccentInvalid     = "org_accent_invalid"
	errCodeImageUnsupported     = "image_unsupported_type"
	errCodeImageTooLarge        = "image_too_large"
	errCodeImageDimensions      = "image_dimensions_too_large"
	errCodeImageInvalid         = "image_invalid"
	errCodeImageURLInvalid      = "image_url_invalid"
	errCodeImageURLBlocked      = "image_url_blocked"
	errCodeImageURLFetchFailed  = "image_url_fetch_failed"
	errCodeImageURLDisabled     = "image_url_import_disabled"
	errCodeImageImportBusy      = "image_import_busy"
	errCodeCommitUnsigned       = "commit_signature_unsigned"
	errCodeCommitUnknownKey     = "commit_signature_unknown_key"
	errCodeCommitBadSignature   = "commit_signature_invalid"
	errCodeCommitUnsupported    = "commit_signature_unsupported"
	errCodeCommitUnverifiable   = "commit_signature_unverifiable"
	errCodeTokenIPNotAllowed    = "token_ip_not_allowed" //nolint:gosec // error code, not a credential

	errCodeAppNotFound        = "app_not_found"
	errCodeDatabaseNotFound   = "database_not_found"
	errCodeNodeNotFound       = "node_not_found"
	errCodeAppNameTaken       = "app_name_taken"
	errCodeAppNameHeld        = "app_name_held"
	errCodeDatabaseNameTaken  = "database_name_taken"
	errCodeDeployInProgress   = "deploy_in_progress"
	errCodeMasterKeyMissing   = "master_key_missing"
	errCodeGitSourceMissing   = "git_source_missing"
	errCodeRegistryCredGone   = "registry_credential_not_found" //nolint:gosec // error code name, not a credential
	errCodeBackupNotFound     = "backup_not_found"
	errCodePortInvalid        = "port_invalid"
	errCodeQuotaExceeded      = "quota_exceeded"
	errCodeTelemetryNotConfig = "telemetry_not_configured"

	envLeftoverVolumeTimeout = "APP_LEFTOVER_VOLUME_CHECK_TIMEOUT"
	defaultLeftoverTimeout   = 5 * time.Second

	dockerUnavailableMessage = "Docker is not responding on this server. Actions that need the engine are paused until it is back."
)

type errorFix struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Command is the CLI command for the fix, when there is one.
	Command string `json:"command,omitempty"`
}

// typedError is the body of a classified failure. Error mirrors Message so
// clients that only read `error` still show the human text.
type typedError struct {
	Error     string    `json:"error"`
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Fix       *errorFix `json:"fix,omitempty"`
	RequestID string    `json:"request_id,omitempty"`
	status    int
}

// classifyError maps a wrapped cause to a typed response, or nil when the
// cause is unknown and should stay a generic 500.
func classifyError(err error) *typedError {
	t := classifyCause(err)
	if t != nil && t.Fix == nil {
		t.Fix = fixForCode(t.Code)
	}
	return t
}

func classifyCause(err error) *typedError {
	if err == nil {
		return nil
	}
	mk := func(status int, code, msg string, fix *errorFix) *typedError {
		return &typedError{Error: msg, Code: code, Message: msg, Fix: fix, status: status}
	}
	text := strings.ToLower(err.Error())
	var netErr net.Error
	switch {
	case errors.Is(err, store.ErrHeldStateMoved) || errors.Is(err, errHeldStateUnreadable):
		// The message names what moved, so it must reach the agent.
		return mk(http.StatusConflict, iac.CodePlanStale, err.Error(), nil)
	case errors.Is(err, hubs.ErrRestoreFailed):
		// The operator must run a recheck, so the cause is the message, not a generic 500.
		return mk(http.StatusInternalServerError, errCodeInternal, hubs.ErrRestoreFailed.Error(), nil)
	case errors.Is(err, errPreviewGateNotResynced):
		// The message names the previews to retry, so it must reach the operator.
		return mk(http.StatusInternalServerError, errCodeInternal, err.Error(), nil)
	case errors.Is(err, syscall.ENOSPC) || strings.Contains(text, "no space left on device"):
		return mk(http.StatusInsufficientStorage, errCodeDiskFull,
			"The server is out of disk space. Free some space and try again.",
			&errorFix{ID: "disk.reclaim", Label: "Free up disk space"})
	case errors.Is(err, docker.ErrDaemonUnresponsive) || dockerclient.IsErrConnectionFailed(err) ||
		strings.Contains(text, "docker-guard.sock") || strings.Contains(text, "upstream docker daemon unreachable") || strings.Contains(text, "cannot connect to the docker daemon") ||
		strings.Contains(text, "failed to connect to the docker api") ||
		isDockerSocketDialError(text):
		msg := dockerUnavailableMessage + " Fix: start Docker and check the socket path (" + dockerSocketHint() + ")."
		return mk(http.StatusServiceUnavailable, errCodeDockerUnavailable, msg,
			&errorFix{ID: "docker.recheck", Label: "Start Docker, then re-check"})
	case errors.As(err, new(*store.ErrWildcardNeedsRoot)):
		return mk(http.StatusForbidden, wildcardNeedsRoot, "only a root user can add a wildcard domain", nil)
	case errors.As(err, new(*store.ErrDomainTaken)):
		var taken *store.ErrDomainTaken
		errors.As(err, &taken)
		msg := taken.Error()
		if taken.Reason == "" && taken.Owner != store.StandaloneDomainOwner {
			// No request here to check what the caller can read, so never name the app.
			msg = hiddenOwnerMessage(taken.Domain)
		}
		return mk(http.StatusConflict, errCodeDomainTaken, msg, nil)
	case errors.Is(err, store.ErrEnvKeyInvalid):
		return mk(http.StatusBadRequest, errCodeEnvKeyInvalid, err.Error(), nil)
	case errors.Is(err, store.ErrInvalidServiceName):
		return mk(http.StatusBadRequest, errCodeInvalidServiceName, err.Error(), nil)
	case errors.As(err, new(*store.HeldVolumeError)):
		var held *store.HeldVolumeError
		errors.As(err, &held)
		return mk(http.StatusConflict, errCodeNameUnavailable, held.Error(), nil)
	case errors.Is(err, store.ErrNameInUseOnServer):
		return mk(http.StatusConflict, errCodeNameUnavailable, "this name is in use on the server", nil)
	case errors.Is(err, store.ErrNameTaken):
		return mk(http.StatusConflict, errCodeNameUnavailable, "name is not available", nil)
	case errors.Is(err, store.ErrEnvDualHome):
		return mk(http.StatusConflict, errCodeEnvDualHome, "a key would be both a plain variable and a secret ("+err.Error()+"); keep one", nil)
	case strings.Contains(text, "database is locked") || strings.Contains(text, "sqlite_busy") || strings.Contains(text, "sqlite_locked"):
		return mk(http.StatusServiceUnavailable, errCodeDatabaseBusy,
			"The control plane database is busy. Try again in a few seconds.", nil)
	case strings.Contains(text, "no such host") || strings.Contains(text, "registry") && (strings.Contains(text, "dial tcp") || strings.Contains(text, "timeout") || strings.Contains(text, "unreachable")):
		return mk(http.StatusBadGateway, errCodeRegistryUnreachable,
			"The image registry could not be reached. Check the server's network and try again.", nil)
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) ||
		(errors.As(err, &netErr) && netErr.Timeout()):
		return mk(http.StatusGatewayTimeout, errCodeTimeout,
			"The operation took too long and was stopped. Try again.", nil)
	}
	return nil
}

// leftoverVolumeTimeout bounds the leftover-volume Docker call so a hung
// daemon cannot hold a create request open.
func leftoverVolumeTimeout() time.Duration {
	if v, err := time.ParseDuration(os.Getenv(envLeftoverVolumeTimeout)); err == nil && v > 0 {
		return v
	}
	return defaultLeftoverTimeout
}

// dockerDegraded reports whether the Docker health state says the daemon is
// not answering, without making a Docker call.
func (rt *Router) dockerDegraded() bool {
	rep, ok := rt.dockerPinger.(unresponsiveReporter)
	return ok && !rep.UnresponsiveSince().IsZero()
}

// rejectIfDockerDegraded writes the typed 503 and returns true when Docker is down.
func (rt *Router) rejectIfDockerDegraded(w http.ResponseWriter) bool {
	if !rt.dockerDegraded() {
		return false
	}
	t := classifyError(docker.ErrDaemonUnresponsive)
	t.RequestID = w.Header().Get(requestIDHeader)
	writeJSON(w, t.status, t)
	return true
}

// isDockerSocketDialError catches raw dial failures on a unix socket that the
// Docker client did not wrap as a connection error.
func isDockerSocketDialError(text string) bool {
	return strings.Contains(text, "dial unix") &&
		(strings.Contains(text, "no such file") || strings.Contains(text, "connection refused") || strings.Contains(text, "permission denied"))
}

// dockerSocketHint names the configured engine endpoint for the fix line.
func dockerSocketHint() string {
	if h := os.Getenv("DOCKER_HOST"); h != "" {
		return h
	}
	return dockerclient.DefaultDockerHost
}
