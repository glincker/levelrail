// Package eventtypes holds the platform's event type list with no dependencies,
// so generators can read it without pulling in delivery code.
package eventtypes

import "sort"

// Node move and drain events.
const (
	MoveStarted    = "moves.started"
	MoveFinished   = "moves.finished"
	MoveRolledBack = "moves.rolled_back"
	MoveCanceled   = "moves.canceled"
	DrainStarted   = "drains.started"
	DrainFinished  = "drains.finished"
)

// Deploy outcome events, sent once per attempt and state change.
const (
	DeploySucceeded  = "deploys.succeeded"
	DeployFailed     = "deploys.failed"
	DeployRolledBack = "deploys.rolled_back"
)

// Server warning events, sent when a warning episode opens and when it clears.
const (
	AttentionOpened  = "attention.opened"
	AttentionCleared = "attention.cleared"
)

// Incident lifecycle events, carrying ids and a link only.
const (
	IncidentOpened   = "incidents.opened"
	IncidentResolved = "incidents.resolved"
)

// knownEventTypes seeds the UI picker; subscriptions also accept any
// "family.*" prefix or exact type the platform emits.
var knownEventTypes = []string{
	"apps.create", "apps.update", "apps.delete", "apps.deploy", "apps.rollback",
	"databases.create", "databases.delete",
	"users.create", "users.update", "users.delete",
	"tokens.create", "tokens.delete", "tokens.rotated", "tokens.expiring", "tokens.expired",
	"git_connections.reauth_needed", "git_connections.expiring",
	"settings.update",
	"cleanup.run", "cleanup.failed",
	"stacks.applied", "stacks.approval_requested", "stacks.approved",
	"stacks.rolled_back", "stacks.drifted", "stacks.apply_failed",
	"stacks.plan_started", "stacks.plan_finished",
	"stacks.sync_pending", "stacks.sync_failed", "stacks.sync_triggered",
	"stacks.cloud_state_recovered",
	"iac.drift_detected", "iac.drift_cleared",
	"cloudflare.drift",
	"cert.renewed",
	"host.pressure",
	"release_binding.retargeted", "release_binding.unbound",
	AttentionOpened, AttentionCleared,
	MoveStarted, MoveFinished, MoveRolledBack, MoveCanceled,
	DrainStarted, DrainFinished,
	DeploySucceeded, DeployFailed, DeployRolledBack,
	IncidentOpened, IncidentResolved,
}

// All lists the event types the platform emits today, sorted.
func All() []string {
	// ref: 7d085b0775cc
	out := append([]string(nil), knownEventTypes...)
	sort.Strings(out)
	return out
}
