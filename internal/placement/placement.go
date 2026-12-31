// Package placement is the multi-node scheduler: label selectors, a fit
// check against node CPU, memory and disk headroom, then a spread that
// prefers the most headroom. Taints and bin-packing are opt in; the default spreads.
package placement

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// ErrNoEligibleNode is returned when no candidate passes every filter.
var ErrNoEligibleNode = errors.New("placement: no eligible node")

// Candidate is one node as the scheduler sees it.
type Candidate struct {
	ID          string
	Name        string
	Labels      map[string]string
	Schedulable bool
	Online      bool
	// RelayOnly marks a node that only serves a cluster relay; it never takes a workload.
	RelayOnly bool
	// Load is how many apps and databases already run there.
	Load int
	// Capacity is what the node reported; Requested is what workloads
	// already placed on it asked for.
	Capacity  Capacity
	Requested Resources
	// Taints repel workloads that do not tolerate them.
	Taints []Taint
	// Workloads are the labels of each workload already on the node, used by
	// affinity rules. The caller leaves out the workload being placed.
	Workloads []map[string]string
	// Unreachable marks a node the control plane has no traffic path to, so it takes no new workload.
	Unreachable bool
	// MaintenanceUntil is the end of a maintenance window open now; zero means none.
	MaintenanceUntil time.Time
	// Arch is the node's CPU type (amd64, arm64); empty means unknown and never blocks.
	Arch string
}

// Selector is a set of key=value pairs a node's labels must all carry.
type Selector map[string]string

var (
	labelKeyRE   = lazyre.New(`^[a-z0-9]([a-z0-9._/-]{0,61}[a-z0-9])?$`)
	labelValueRE = lazyre.New(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)
)

// maxLabels bounds a label set so a node or selector row stays small.
const maxLabels = 32

// ValidateLabels checks keys and values are short, plain identifiers.
func ValidateLabels(labels map[string]string) error {
	// build: 4dbe384bdd4c
	if len(labels) > maxLabels {
		return fmt.Errorf("at most %d labels are allowed, got %d", maxLabels, len(labels))
	}
	for k, v := range labels {
		if !labelKeyRE.MatchString(k) {
			return fmt.Errorf("label key %q must be lowercase letters, digits, '.', '_', '-' or '/', 1 to 63 characters", k)
		}
		if !labelValueRE.MatchString(v) {
			return fmt.Errorf("label %q value %q must be letters, digits, '.', '_' or '-', 1 to 63 characters", k, v)
		}
	}
	return nil
}

// ParseLabels turns ["k=v", ...] into a validated map.
func ParseLabels(pairs []string) (map[string]string, error) {
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			return nil, fmt.Errorf("label %q must be key=value", p)
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if err := ValidateLabels(out); err != nil {
		return nil, err
	}
	return out, nil
}

// Matches reports whether labels satisfy every pair in sel.
func (sel Selector) Matches(labels map[string]string) bool {
	for k, v := range sel {
		if got, ok := labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// String renders sel as sorted "k=v,k=v".
func (sel Selector) String() string {
	parts := make([]string, 0, len(sel))
	for k, v := range sel {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// Request is what one placement decision needs.
type Request struct {
	Selector Selector
	// Exclude is skipped outright, typically the node being drained.
	Exclude string
	// Needs are the workload's total requests; zero asks for nothing.
	Needs  Resources
	Policy Policy
	// Prefer wins when it is eligible, e.g. the node that serves ingress.
	Prefer string
	// Peers are node IDs already running this workload's other replicas.
	Peers []string
	// Tolerations let the workload land on tainted nodes.
	Tolerations []Toleration
	// Affinity is the workload's optional placement rules.
	Affinity Affinity
	// ImageArchs are the CPU types the image has a build for; empty means unknown and never blocks.
	ImageArchs []string
	aff        *affinityState
}

// Rejection says why one candidate was filtered out.
type Rejection struct {
	NodeID string `json:"node_id"`
	Reason string `json:"reason"`
}

// Decision is the chosen node and the full account of how it was chosen.
type Decision struct {
	NodeID     string       `json:"node_id"`
	Why        string       `json:"why"`
	Needs      Resources    `json:"needs"`
	Policy     Policy       `json:"policy"`
	Considered []Evaluation `json:"considered"`
	Rejected   []Rejection  `json:"rejected"`
	Warnings   []string     `json:"warnings,omitempty"`
}

// CapacityBlocked reports whether any node was refused for lack of room.
func (d Decision) CapacityBlocked() bool {
	for _, e := range d.Considered {
		if e.Capacity {
			return true
		}
	}
	return false
}

// ReasonUnreachable is why a node with no traffic path from the control plane is skipped.
const ReasonUnreachable = "no traffic path from the control plane (mesh off and no agent tunnel)"

// NamedFilter is one structural check. Reason returns "" when c passes.
type NamedFilter struct {
	Name   string
	Reason func(c Candidate, req Request) string
}

// Filters is the ordered basic filter chain. Scoring stays out of it: a filter
// only says yes or no with a reason, so the order never changes the outcome set.
var Filters = []NamedFilter{
	{"excluded", func(c Candidate, req Request) string {
		if c.ID == req.Exclude {
			return "excluded"
		}
		return ""
	}},
	{"relay-only", func(c Candidate, _ Request) string {
		if c.RelayOnly {
			return "cluster agent node"
		}
		return ""
	}},
	{"maintenance", func(c Candidate, _ Request) string {
		if !c.MaintenanceUntil.IsZero() {
			return "maintenance window until " + c.MaintenanceUntil.UTC().Format(time.RFC3339)
		}
		return ""
	}},
	{"schedulable", func(c Candidate, _ Request) string {
		if !c.Schedulable {
			return "cordoned"
		}
		return ""
	}},
	{"online", func(c Candidate, _ Request) string {
		if !c.Online {
			return "offline"
		}
		return ""
	}},
	{"reachable", func(c Candidate, _ Request) string {
		if c.Unreachable {
			return ReasonUnreachable
		}
		return ""
	}},
	{"cpu-type", CPUReason},
	{"labels", func(c Candidate, req Request) string {
		if !req.Selector.Matches(c.Labels) {
			return "labels do not match " + req.Selector.String()
		}
		return ""
	}},
	{"taints", func(c Candidate, req Request) string {
		if hard, _ := untolerated(c.Taints, req.Tolerations); len(hard) > 0 {
			return taintReason(hard)
		}
		return ""
	}},
	{"node-affinity", func(c Candidate, req Request) string {
		for _, t := range req.Affinity.NodeRequired {
			if !t.Matches(c.Labels) {
				return "node affinity not met: needs label " + t.String()
			}
		}
		return ""
	}},
}

// FilterVerdict is one filter's answer for one node.
type FilterVerdict struct {
	Filter string `json:"filter"`
	Pass   bool   `json:"pass"`
	Reason string `json:"reason,omitempty"`
}

// Verdicts runs every filter, not only up to the first failure, so an
// operator sees all the reasons a node was skipped.
func Verdicts(c Candidate, req Request) []FilterVerdict {
	out := make([]FilterVerdict, 0, len(Filters))
	for _, f := range Filters {
		r := f.Reason(c, req)
		out = append(out, FilterVerdict{Filter: f.Name, Pass: r == "", Reason: r})
	}
	return out
}

// Filter returns why c may not take req, or "" when it may.
func Filter(c Candidate, req Request) string {
	for _, f := range Filters {
		if r := f.Reason(c, req); r != "" {
			return r
		}
	}
	return ""
}

// Spread filters out nodes that cannot take req, then picks the one that
// keeps the most headroom. Nodes whose capacity is unknown rank after every
// verified node; ties fall to load, then node id, so the choice is stable.
func Spread(cands []Candidate, req Request) (Decision, error) {
	d := newDecision(cands, req)
	applyZones(cands, d.Considered)
	ranked := rank(d.Considered)
	if len(ranked) == 0 {
		return d, fmt.Errorf("%w: %s", ErrNoEligibleNode, summarize(d.Rejected))
	}
	prefer := false
	for i, e := range ranked {
		if req.Prefer != "" && e.NodeID == req.Prefer {
			ranked[0], ranked[i] = ranked[i], ranked[0]
			prefer = true
			break
		}
	}
	d.NodeID = ranked[0].NodeID
	d.Why = explainWinner(ranked, prefer)
	if hasPreferences(cands, req) {
		d.Warnings = append(d.Warnings, WarnPreferences)
	}
	if ranked[0].Unverified {
		d.Warnings = append(d.Warnings, "capacity is unknown on the chosen node, so the fit could not be verified")
	}
	return d, nil
}

// OrdinalPeers builds Request.Peers for an ordered workload: the nodes of
// every other placed ordinal, listed by ordinal so the result is stable.
func OrdinalPeers(placed map[int]string, self int) []string {
	ords := make([]int, 0, len(placed))
	for o, n := range placed {
		if o != self && n != "" {
			ords = append(ords, o)
		}
	}
	sort.Ints(ords)
	peers := make([]string, 0, len(ords))
	for _, o := range ords {
		peers = append(peers, placed[o])
	}
	return peers
}

// Pinned records an operator's explicit choice. It is honored even when the
// node lacks room, and the shortfall is carried as a warning.
func Pinned(cands []Candidate, req Request, nodeID string) Decision {
	d := newDecision(cands, req)
	d.NodeID = nodeID
	d.Why = "pinned by the operator"
	for _, e := range d.Considered {
		if e.NodeID == nodeID && !e.Eligible {
			d.Warnings = append(d.Warnings, "the pinned node does not currently fit: "+e.Reason)
		}
	}
	return d
}

func newDecision(cands []Candidate, req Request) Decision {
	req.aff = buildAffinityState(cands, req.Affinity)
	d := Decision{Needs: req.Needs, Policy: req.Policy.withDefaults(), Considered: make([]Evaluation, 0, len(cands))}
	for _, c := range cands {
		e := Evaluate(c, req)
		d.Considered = append(d.Considered, e)
		if !e.Eligible {
			d.Rejected = append(d.Rejected, Rejection{NodeID: c.ID, Reason: e.Reason})
		}
	}
	return d
}

// Check validates an explicit target against req, the manual-assignment path.
func Check(c Candidate, req Request) error {
	if reason := Filter(c, req); reason != "" {
		return Refusal(c, reason)
	}
	return nil
}

// Refusal is the error for a node that may not take a workload, whoever judged it.
func Refusal(c Candidate, reason string) error {
	// State words read as "is cordoned"; longer reasons are full clauses.
	verb := ": "
	if !strings.Contains(reason, " ") {
		verb = " is "
	}
	return fmt.Errorf("%w: node %s%s%s", ErrNoEligibleNode, displayName(c), verb, reason)
}

func displayName(c Candidate) string {
	if c.Name != "" {
		return c.Name
	}
	return c.ID
}

func summarize(rej []Rejection) string {
	if len(rej) == 0 {
		return "no nodes are registered"
	}
	parts := make([]string, 0, len(rej))
	for _, r := range rej {
		if r.Reason == "excluded" {
			continue
		}
		parts = append(parts, r.NodeID+": "+r.Reason)
	}
	if len(parts) == 0 {
		return "no other node is registered: a remote placement needs a second worker node and a traffic path to it (mesh or agent tunnel)"
	}
	return strings.Join(parts, "; ")
}
