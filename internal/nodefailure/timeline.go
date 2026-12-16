package nodefailure

import (
	"strings"
)

// AuditActor is the actor name every failure audit row is written under.
const AuditActor = "node-failure"

// AuditActionPrefix selects every failure audit row by its action name.
const AuditActionPrefix = "node.failure."

// TimelineEvent is one audit row of a node failure read back as a step.
type TimelineEvent struct {
	At     string `json:"at"`
	Phase  string `json:"phase,omitempty"`
	Action string `json:"action,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Name   string `json:"name,omitempty"`
	Target string `json:"target,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ParseAuditEvent turns an audit action and detail into a timeline step and the node it is about.
// ok is false for rows this controller did not write or whose detail cannot be read.
func ParseAuditEvent(action, detail string) (ev TimelineEvent, nodeID string, ok bool) {
	// ref: fb323dbae29a
	switch action {
	case auditUnreachable, auditRecovering, auditRecovered, auditLost:
		phase := map[string]string{auditUnreachable: "unreachable", auditRecovering: "recovering", auditRecovered: "resolved", auditLost: "lost"}[action]
		rest, found := strings.CutPrefix(detail, "node ")
		if !found {
			return ev, "", false
		}
		id, why, _ := strings.Cut(rest, " ")
		return TimelineEvent{Phase: phase, Reason: why}, id, id != ""
	case auditReschedule:
		return parseMove(detail)
	case auditFence:
		f := strings.Fields(detail)
		if len(f) < 4 || f[len(f)-2] != "on" {
			return ev, "", false
		}
		return TimelineEvent{Action: "fence", Kind: f[0], Name: f[1], Reason: "stale copy stopped"}, f[len(f)-1], true
	case auditResolve:
		return parseResolve(detail)
	}
	return ev, "", false
}

// parseMove reads "kind name from NODE to TARGET" with an optional " failed: why" tail.
func parseMove(detail string) (TimelineEvent, string, bool) {
	f := strings.Fields(detail)
	if len(f) < 6 || f[2] != "from" || f[4] != "to" {
		return TimelineEvent{}, "", false
	}
	ev := TimelineEvent{Action: "move", Kind: f[0], Name: f[1]}
	tail := strings.Join(f[5:], " ")
	if target, why, failed := strings.Cut(tail, " failed: "); failed {
		ev.Action, ev.Reason, tail = "fail", why, target
	}
	if tail != "-" {
		ev.Target = tail
	}
	return ev, f[3], true
}

// parseResolve reads "action kind name on node NODE target=T".
func parseResolve(detail string) (TimelineEvent, string, bool) {
	f := strings.Fields(detail)
	if len(f) < 6 || f[3] != "on" || f[4] != "node" {
		return TimelineEvent{}, "", false
	}
	ev := TimelineEvent{Action: f[0], Kind: f[1], Name: f[2]}
	if len(f) > 6 {
		ev.Target = strings.TrimPrefix(f[6], "target=")
	}
	return ev, f[5], true
}
