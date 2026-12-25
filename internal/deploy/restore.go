package deploy

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// snapshotRecorded reports whether snap holds a real config capture; very
// old attempts predate snapshots and restore nothing.
func snapshotRecorded(snap store.DeployAttemptSnapshot) bool {
	return len(snap.Env) > 0 || snap.Port != 0 || snap.Health != nil || snap.Replicas != 0 || snap.Strategy != "" || snap.Resources != nil
}

// SharedSecretLister reads which shared env keys are secrets, never their values.
type SharedSecretLister interface {
	ListProjectSecretEnvKeys(ctx context.Context, projectID string) ([]string, error)
	GetProjectOrganizationID(ctx context.Context, projectID string) (string, error)
	ListOrganizationSecretEnvKeys(ctx context.Context, orgID string) ([]string, error)
	ListEnvironmentSecretEnvKeys(ctx context.Context, environmentID string) ([]string, error)
}

var _ SharedSecretLister = (*store.DB)(nil)

// SharedSecretKeys names the secrets svc inherits from its environment, project
// and organization. A src that cannot list them inherits none.
func SharedSecretKeys(ctx context.Context, src any, svc store.DesiredService) ([]string, error) {
	l, ok := src.(SharedSecretLister)
	if !ok {
		return nil, nil
	}
	var out []string
	if svc.EnvironmentID != "" {
		keys, err := l.ListEnvironmentSecretEnvKeys(ctx, svc.EnvironmentID)
		if err != nil {
			return nil, fmt.Errorf("deploy: environment secret keys: %w", err)
		}
		out = append(out, keys...)
	}
	if svc.ProjectID == "" || svc.Labels[spec.NoSharedEnvLabel] != "" {
		return out, nil
	}
	keys, err := l.ListProjectSecretEnvKeys(ctx, svc.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("deploy: project secret keys: %w", err)
	}
	out = append(out, keys...)
	orgID, err := l.GetProjectOrganizationID(ctx, svc.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("deploy: project organization: %w", err)
	}
	if orgID == "" {
		return out, nil
	}
	if keys, err = l.ListOrganizationSecretEnvKeys(ctx, orgID); err != nil {
		return nil, fmt.Errorf("deploy: organization secret keys: %w", err)
	}
	return append(out, keys...), nil
}

// boundKeys are the env names current gets from a secret, vault or database
// source, plus the shared secrets it does not override with its own literal.
func boundKeys(current store.DesiredService, sharedSecrets []string) map[string]bool {
	bound := map[string]bool{}
	for _, name := range store.SecretEnvNames(current.SecretEnv) {
		bound[name] = true
	}
	for name := range current.VaultEnv {
		bound[name] = true
	}
	for name := range current.DatabaseEnv {
		bound[name] = true
	}
	if a := current.DatabaseAttachment; a != nil && a.EnvVar != "" {
		bound[a.EnvVar] = true
	}
	for _, name := range sharedSecrets {
		if _, own := current.Env[name]; !own {
			bound[name] = true
		}
	}
	return bound
}

// RestoreSnapshot restores snap's env literals, port, health, replicas,
// strategy, resources and labels onto current. Secret references, domains,
// volumes and host ports stay current: rolling them back can cut traffic or data.
// sharedSecrets comes from SharedSecretKeys.
func RestoreSnapshot(current store.DesiredService, snap store.DeployAttemptSnapshot, sharedSecrets []string) store.DesiredService {
	out := restoreProcesses(current, snap)
	if !snapshotRecorded(snap) {
		return out
	}
	inSnap := make(map[string]bool, len(snap.Env))
	env := make(map[string]string, len(current.Env))
	bound := boundKeys(current, sharedSecrets)
	for _, k := range snap.Env {
		inSnap[k.Key] = true
		// A key made secret since the snapshot must not come back in plain text.
		if k.Kind == store.DeployAttemptEnvKindLiteral && !bound[k.Key] {
			env[k.Key] = k.Value
		}
	}
	for k, v := range current.Env {
		if _, set := env[k]; set {
			continue
		}
		if inSnap[k] {
			env[k] = v
		}
	}
	out.Env = env
	out.EnvDirty = false
	if snap.Port != 0 {
		out.Port = snap.Port
	}
	// Snapshots taken before run-to-completion was recorded lack Restart.
	out.Health = store.KeepComposeHealth(snap.Health, current.Health)
	if snap.Replicas > 0 {
		out.Replicas = snap.Replicas
	}
	if snap.Strategy != "" {
		out.Strategy = snap.Strategy
	}
	out.Resources = snap.Resources
	if snap.Labels != nil {
		out.Labels = snap.Labels
	}
	return out
}

// restoreProcesses sets the definitions snap ran with, added and removed ones
// included. An attempt without a capture keeps the current definitions.
func restoreProcesses(current store.DesiredService, snap store.DeployAttemptSnapshot) store.DesiredService {
	if !snap.ProcessesRecorded {
		return current
	}
	procs := maps.Clone(snap.Processes)
	if procs == nil {
		procs = map[string]spec.Process{}
	}
	current.ProcessUpdate = &procs
	return current
}

// stopPreviewWorkers zeroes the workers of a pull request preview an image deploy or rollback is about to
// change: they start again only after the next push proves the database is its own. Unknown refuses.
func stopPreviewWorkers(ctx context.Context, src any, svc store.DesiredService) (store.DesiredService, error) {
	var procs map[string]spec.Process
	if svc.ProcessUpdate != nil {
		procs = *svc.ProcessUpdate
	} else if r, ok := src.(processReader); ok {
		var err error
		if procs, err = r.GetServiceProcesses(ctx, svc.Name); err != nil {
			return svc, fmt.Errorf("read worker processes: %w", err)
		}
	}
	workers := spec.WorkerNames(procs)
	if len(workers) == 0 {
		return svc, nil
	}
	lookup, ok := src.(interface {
		IsPreviewService(ctx context.Context, service string) (bool, error)
	})
	if !ok {
		return svc, errors.New("cannot tell whether this app is a preview, refusing to start its workers")
	}
	preview, err := lookup.IsPreviewService(ctx, svc.Name)
	if err != nil {
		return svc, err
	}
	if !preview {
		return svc, nil
	}
	procs = zeroWorkers(procs)
	svc.ProcessUpdate, svc.RollbackNote = &procs, ""
	return svc, nil
}

// zeroWorkers is procs with every worker at zero replicas.
func zeroWorkers(procs map[string]spec.Process) map[string]spec.Process {
	out := maps.Clone(procs)
	for _, name := range spec.WorkerNames(out) {
		w, none := out[name], 0
		w.Replicas = &none
		out[name] = w
	}
	return out
}

// legacyProcessesNote tells the operator a rollback could not restore workers.
const legacyProcessesNote = "worker processes kept: that deploy predates process snapshots"

// MarkRollback keeps a rollback to a release that already served from running
// its release command again, even when it deploys a pinned reference.
func MarkRollback(next *store.DesiredService, target store.DeployAttempt) {
	if target.RolloutState == store.RolloutStateServing || target.RolloutState == store.RolloutStateSuperseded {
		next.SkipRelease = true
	}
}

// RestoreAttempt is current restored to target's config and processes.
func RestoreAttempt(current store.DesiredService, target store.DeployAttempt, sharedSecrets []string) store.DesiredService {
	out := RestoreSnapshot(current, target.Snapshot, sharedSecrets)
	MarkRollback(&out, target)
	if !target.Snapshot.ProcessesRecorded {
		out.RollbackNote = legacyProcessesNote
	}
	return out
}

// RollbackProcesses is for rollbacks that only change the image: it restores
// the processes of the attempt that deployed image, found by id or reference
// among attempts (newest first). Config stays current.
func RollbackProcesses(current store.DesiredService, attempts []store.DeployAttempt, id, image string) store.DesiredService {
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		if ref, _ := RollbackRef(a, nil); a.ID != id && (id != "" || (a.Image != image && ref != image)) {
			continue
		}
		out := restoreProcesses(current, a.Snapshot)
		MarkRollback(&out, a)
		if !a.Snapshot.ProcessesRecorded {
			out.RollbackNote = legacyProcessesNote
		}
		return out
	}
	return current
}

// RollbackDesired is current restored to target's config, plus the image
// reference to deploy it with. A pinned local tag never exists in any
// registry, so an always-pull policy is cleared when the pin is used.
func RollbackDesired(current store.DesiredService, target store.DeployAttempt, pin *store.RollbackPin, sharedSecrets []string) (svc store.DesiredService, ref string, contentSafe bool) {
	svc = RestoreAttempt(current, target, sharedSecrets)
	ref, contentSafe = RollbackRef(target, pin)
	if LocalOnlyRef(pin, ref) {
		svc.PullPolicy = ""
	}
	return svc, ref, contentSafe
}

// RollbackRef is the image reference that redeploys exactly target's
// content: its registry digest when it had one, else its rollback pin,
// else the bare tag (the caller must verify a bare tag still matches).
func RollbackRef(target store.DeployAttempt, pin *store.RollbackPin) (ref string, contentSafe bool) {
	switch {
	case target.ImageDigest != "" && (target.DigestReason == store.DigestReasonResolved || target.DigestReason == store.DigestReasonPinned):
		return docker.PinImageRef(docker.UnpinImageRef(target.Image), target.ImageDigest), true
	case pin != nil && pin.PinRef != "":
		return pin.PinRef, true
	default:
		return target.Image, false
	}
}

// LocalOnlyRef reports whether ref is a rollback pin tag, which exists in
// no registry and so must never be pulled.
func LocalOnlyRef(pin *store.RollbackPin, ref string) bool {
	return pin != nil && pin.PinRef != "" && ref == pin.PinRef
}
