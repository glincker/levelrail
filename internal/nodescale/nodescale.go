// Package nodescale finds cloud nodes that sit idle and could be scaled in.
// This release is dry run only: it reports would_destroy events and never
// destroys anything.
package nodescale

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
)

const (
	// EventWouldDestroy is the only event kind; nothing is ever destroyed here.
	EventWouldDestroy = "would_destroy"
	// LabelAutoscale opts a node in when set to LabelAutoscaleOn.
	LabelAutoscale = "autoscale"
	// LabelAutoscaleOn is the opt-in value.
	LabelAutoscaleOn = "on"
	// DefaultPool names the pool of a node that matches no pool selector.
	DefaultPool = "default"
)

// Node is what the evaluator needs to know about one node.
type Node struct {
	ID   string
	Name string
	// Pools are the pools whose selector matches the node; empty means DefaultPool.
	Pools  []string
	Labels map[string]string
	// Provisioned is true when Levelrail created the node through cloud provisioning.
	Provisioned  bool
	ControlPlane bool
	// Workloads counts apps and databases placed on the node.
	Workloads int
	// HoldsVolumes is true when the node may hold the only copy of a volume,
	// for example while a volume move to or from it is running.
	HoldsVolumes bool
	// MonthlyPrice is zero when unknown.
	MonthlyPrice float64
}

// Source lists the nodes to evaluate.
type Source interface {
	Nodes(ctx context.Context) ([]Node, error)
}

// Settings are the runtime tunables, read on every pass.
type Settings interface {
	Enabled(ctx context.Context) bool
	IdleMinutes(ctx context.Context) int
}

// Event is one would_destroy finding.
type Event struct {
	Kind         string    `json:"kind"`
	NodeID       string    `json:"node_id"`
	NodeName     string    `json:"node_name"`
	Pool         string    `json:"pool"`
	IdleMinutes  int       `json:"idle_minutes"`
	MonthlyPrice *float64  `json:"monthly_price,omitempty"`
	At           time.Time `json:"at"`
}

// Candidate is a node a real scale-in would remove.
type Candidate struct {
	NodeID       string   `json:"node_id"`
	NodeName     string   `json:"node_name"`
	Pool         string   `json:"pool"`
	IdleMinutes  int      `json:"idle_minutes"`
	MonthlyPrice *float64 `json:"monthly_price,omitempty"`
}

// Preview is the read-only answer for the API and CLI.
type Preview struct {
	Enabled           bool        `json:"enabled"`
	DryRunOnly        bool        `json:"dry_run_only"`
	IdleMinutes       int         `json:"idle_minutes"`
	Candidates        []Candidate `json:"candidates"`
	MonthlySaving     float64     `json:"monthly_saving"`
	UnpricedCandidate int         `json:"unpriced_candidates"`
}

// Worker evaluates nodes and emits events. It holds idle timers in memory, so a
// restart only delays a finding, never invents one.
type Worker struct {
	src      Source
	settings Settings
	emit     func(Event)
	interval time.Duration

	selector Selector

	mu        sync.Mutex
	idleSince map[string]time.Time
	emitted   map[string]bool
}

// Fact is one node with its idle time, as a selector sees it. Busy nodes run workloads.
type Fact struct {
	Node        Node
	IdleMinutes int
	Busy        bool
}

// Selection is the input of a selector: every node plus the idle threshold in minutes.
type Selection struct {
	IdleMinutes int
	Facts       []Fact
}

// Choice is one node a selector reports as removable.
type Choice struct {
	NodeID string
	Pool   string
	Reason string
}

// Selector picks removable nodes. An error freezes the pass: nothing is reported and no other
// policy takes over. It is injected because this package cannot import the decision engine seam.
type Selector func(ctx context.Context, in Selection) ([]Choice, error)

// WithSelector swaps the selection step; nil keeps the built-in rule.
func (w *Worker) WithSelector(s Selector) *Worker {
	w.selector = s
	return w
}

// New builds a worker. emit may be nil. interval is the evaluation period.
func New(src Source, settings Settings, interval time.Duration, emit func(Event)) *Worker {
	return &Worker{src: src, settings: settings, emit: emit, interval: interval,
		idleSince: map[string]time.Time{}, emitted: map[string]bool{}}
}

// Run evaluates until ctx ends. It schedules ticks on a timer and returns at once.
func (w *Worker) Run(ctx context.Context) {
	footprint.After(ctx, w.interval, w.interval, func(ctx context.Context) { w.Tick(ctx, time.Now()) })
}

// Tick runs one pass and returns the events it emitted. With scale_in off it does nothing.
func (w *Worker) Tick(ctx context.Context, now time.Time) []Event {
	if !w.settings.Enabled(ctx) {
		return nil
	}
	cands, err := w.evaluate(ctx, now)
	if err != nil {
		return nil
	}
	var out []Event
	w.mu.Lock()
	seen := map[string]bool{}
	for _, c := range cands {
		seen[c.NodeID] = true
		if w.emitted[c.NodeID] {
			continue
		}
		w.emitted[c.NodeID] = true
		out = append(out, Event{Kind: EventWouldDestroy, NodeID: c.NodeID, NodeName: c.NodeName, Pool: c.Pool,
			IdleMinutes: c.IdleMinutes, MonthlyPrice: c.MonthlyPrice, At: now})
	}
	for id := range w.emitted {
		if !seen[id] {
			delete(w.emitted, id)
		}
	}
	w.mu.Unlock()
	if w.emit != nil {
		for _, e := range out {
			w.emit(e)
		}
	}
	return out
}

// Preview reports the current candidates without emitting anything.
func (w *Worker) Preview(ctx context.Context, now time.Time) (Preview, error) {
	p := Preview{Enabled: w.settings.Enabled(ctx), DryRunOnly: true, IdleMinutes: w.settings.IdleMinutes(ctx), Candidates: []Candidate{}}
	cands, err := w.evaluate(ctx, now)
	if err != nil {
		return p, err
	}
	for _, c := range cands {
		p.Candidates = append(p.Candidates, c)
		if c.MonthlyPrice != nil {
			p.MonthlySaving += *c.MonthlyPrice
		} else {
			p.UnpricedCandidate++
		}
	}
	return p, nil
}

func poolsOf(n Node) []string {
	if len(n.Pools) == 0 {
		return []string{DefaultPool}
	}
	return n.Pools
}

func members(facts []Fact) map[string]int {
	m := map[string]int{}
	for _, f := range facts {
		for _, p := range poolsOf(f.Node) {
			m[p]++
		}
	}
	return m
}

// removable is the guard both the built-in selection and the check of any injected answer use.
func removable(f Fact, idleMin int, m map[string]int) bool {
	n := f.Node
	if f.Busy || !n.Provisioned || n.ControlPlane || n.HoldsVolumes || n.Labels[LabelAutoscale] != LabelAutoscaleOn {
		return false
	}
	for _, p := range poolsOf(n) {
		if m[p] <= 1 {
			return false
		}
	}
	return f.IdleMinutes >= idleMin
}

// Select is the built-in rule: idle, provisioned, opted in, never the last node of a pool.
func Select(in Selection) []Choice {
	m := members(in.Facts)
	var out []Choice
	for _, f := range in.Facts {
		if removable(f, in.IdleMinutes, m) {
			out = append(out, Choice{NodeID: f.Node.ID, Pool: poolsOf(f.Node)[0], Reason: "idle"})
		}
	}
	return out
}

func builtinSelector(_ context.Context, in Selection) ([]Choice, error) { return Select(in), nil }

func (w *Worker) evaluate(ctx context.Context, now time.Time) ([]Candidate, error) {
	nodes, err := w.src.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	idleMin := w.settings.IdleMinutes(ctx)
	w.mu.Lock()
	live := map[string]bool{}
	facts := make([]Fact, 0, len(nodes))
	for _, n := range nodes {
		live[n.ID] = true
		if n.Workloads > 0 {
			delete(w.idleSince, n.ID)
			facts = append(facts, Fact{Node: n, Busy: true})
			continue
		}
		since, ok := w.idleSince[n.ID]
		if !ok {
			since = now
			w.idleSince[n.ID] = since
		}
		facts = append(facts, Fact{Node: n, IdleMinutes: int(now.Sub(since) / time.Minute)})
	}
	for id := range w.idleSince {
		if !live[id] {
			delete(w.idleSince, id)
		}
	}
	w.mu.Unlock()

	sel := w.selector
	if sel == nil {
		sel = builtinSelector
	}
	in := Selection{IdleMinutes: idleMin, Facts: facts}
	choices, err := sel(ctx, in)
	if err != nil {
		return nil, err
	}
	// The server re-checks every answer, so a decider can only narrow what the built-in guard allows.
	byID := make(map[string]Fact, len(facts))
	for _, f := range facts {
		byID[f.Node.ID] = f
	}
	m := members(facts)
	seen := map[string]bool{}
	var out []Candidate
	for _, ch := range choices {
		f, ok := byID[ch.NodeID]
		if !ok || !removable(f, idleMin, m) {
			return nil, fmt.Errorf("nodescale: selector named %q, which is not removable", ch.NodeID)
		}
		if seen[ch.NodeID] {
			continue
		}
		seen[ch.NodeID] = true
		c := Candidate{NodeID: f.Node.ID, NodeName: f.Node.Name, Pool: poolsOf(f.Node)[0], IdleMinutes: f.IdleMinutes}
		if f.Node.MonthlyPrice > 0 {
			price := f.Node.MonthlyPrice
			c.MonthlyPrice = &price
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out, nil
}
