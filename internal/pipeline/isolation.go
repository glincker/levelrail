package pipeline

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Values of on.pull_request.secrets.
const (
	PRSecretsAll  = "all"
	PRSecretsNone = "none"
)

// DefaultRestrictedPidsLimit caps processes in an isolated job when no setting is wired.
const DefaultRestrictedPidsLimit int64 = 1024

var (
	errIsolatedSecrets = errors.New("secrets are not available to untrusted runs (pull request from a fork, or on.pull_request.secrets: none)")
	errIsolatedStep    = errors.New("this step is not available to untrusted runs (pull request from a fork, or on.pull_request.secrets: none)")
	errForkPlacement   = errors.New("pull request runs from a fork do not run on the control plane: add a build node or name one with the job's node, or turn on the pipelines.fork_runs_on_control_plane setting")
)

// runIsolation picks a new run's level; an inherited level is never lowered.
func runIsolation(def *Definition, opt StartOptions) string {
	// ref: b19a910d8e62
	switch {
	case opt.Fork || opt.Isolation == store.PipelineIsolationFork:
		return store.PipelineIsolationFork
	case opt.Isolation != "":
		return store.PipelineIsolationRestricted
	case (opt.Trigger == TriggerPullRequest || opt.PRNumber > 0) && def.On.PullRequest != nil && def.On.PullRequest.Secrets != "" && def.On.PullRequest.Secrets != PRSecretsAll:
		return store.PipelineIsolationRestricted
	}
	return ""
}

func forkRun(run store.PipelineRun) bool { return run.Isolation == store.PipelineIsolationFork }

// PullRequestRun reports a run of pull request code, whatever started this attempt.
func PullRequestRun(run store.PipelineRun) bool {
	return run.PRNumber > 0 || run.TriggerKind == TriggerPullRequest
}

// InheritedTrust is what a new run of old's commit must carry. A pull request
// run with no number has nothing else to mark it, so it becomes restricted.
func InheritedTrust(old store.PipelineRun) (isolation string, prNumber int) {
	if old.Isolation == "" && old.PRNumber == 0 && old.TriggerKind == TriggerPullRequest {
		return store.PipelineIsolationRestricted, 0
	}
	return old.Isolation, old.PRNumber
}

// InheritedHold keeps a new run of a held or rejected one waiting for its own
// approval, so starting it again never skips the gate.
func InheritedHold(old store.PipelineRun) string {
	if old.HoldState != store.HoldPending && old.HoldState != store.HoldRejected {
		return ""
	}
	if old.HoldReason != "" {
		return old.HoldReason
	}
	return "rerun of a held run"
}

// buildOnly reports whether the run's app is a repository without a hosted app.
func (e *Engine) buildOnly(ctx context.Context, app string) bool {
	st, ok := e.cfg.Store.(interface {
		GetDesiredService(context.Context, string) (*store.DesiredService, error)
	})
	if !ok {
		return false
	}
	svc, err := st.GetDesiredService(ctx, app)
	return err == nil && svc.BuildOnly()
}

// refuseForkNode blocks a fork run from the control plane unless the operator allowed it.
func (e *Engine) refuseForkNode(ctx context.Context, run store.PipelineRun, nodeID string) error {
	local := nodeID == "" || (e.cfg.IsLocalNode != nil && e.cfg.IsLocalNode(nodeID))
	// Build only repositories never put fork code on the control plane, whatever the setting.
	if !forkRun(run) || !local || (e.cfg.ForkOnControlPlane != nil && e.cfg.ForkOnControlPlane(ctx) && !e.buildOnly(ctx, run.AppName)) {
		return nil
	}
	return errForkPlacement
}

// jobCacheMounts gives pull request runs their own cache volumes and fork runs
// none, so code under review never writes what a trusted run reads.
func (jr *jobRun) jobCacheMounts() []jobCacheMount {
	if forkRun(jr.run) {
		return nil
	}
	pr := jr.run.Isolation != "" || untrustedRun(jr.run)
	out := make([]jobCacheMount, 0, len(jr.jd.Cache))
	for _, c := range jr.jd.Cache {
		m := jobCacheMount{volume: jr.e.cacheVolume(jr.run.AppName, c.Key), owner: "plcache-" + c.Key, path: c.Path}
		if pr {
			m.volume, m.owner = jr.e.prCacheVolume(jr.run.AppName, c.Key), "plcache-pr-"+c.Key
		}
		out = append(out, m)
	}
	return out
}

type jobCacheMount struct{ volume, owner, path string }

// restrict tightens an isolated job's container whatever the global hardening mode.
func (jr *jobRun) restrict(spec *docker.ContainerSpec) {
	if jr.run.Isolation == "" {
		return
	}
	limit := DefaultRestrictedPidsLimit
	if f := jr.e.cfg.RestrictedPidsLimit; f != nil {
		if n := f(context.Background()); n > 0 {
			limit = n
		}
	}
	spec.PidsLimit = limit
	spec.CapDrop = []string{"ALL"}
	spec.SecurityOpt = []string{"no-new-privileges"}
}
