package deploy

import (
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

// RestoreSnapshot restores snap's env literals, port, health, replicas,
// strategy, resources and labels onto current. Secret references, domains,
// volumes and host ports stay current: rolling them back can cut traffic or data.
func RestoreSnapshot(current store.DesiredService, snap store.DeployAttemptSnapshot) store.DesiredService {
	out := restoreProcesses(current, snap)
	if !snapshotRecorded(snap) {
		return out
	}
	inSnap := make(map[string]bool, len(snap.Env))
	env := make(map[string]string, len(current.Env))
	for _, k := range snap.Env {
		inSnap[k.Key] = true
		if k.Kind == store.DeployAttemptEnvKindLiteral {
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
func RestoreAttempt(current store.DesiredService, target store.DeployAttempt) store.DesiredService {
	out := RestoreSnapshot(current, target.Snapshot)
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
func RollbackDesired(current store.DesiredService, target store.DeployAttempt, pin *store.RollbackPin) (svc store.DesiredService, ref string, contentSafe bool) {
	svc = RestoreAttempt(current, target)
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
