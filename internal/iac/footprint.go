package iac

import (
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// Capacity verdicts of a plan estimate.
const (
	VerdictFits    = "fits"
	VerdictShort   = "does_not_fit"
	VerdictUnknown = "unknown"
)

// AppSize is one side of an app change; CPU and memory are per replica.
type AppSize struct {
	Replicas    int   `json:"replicas"`
	CPUMilli    int64 `json:"cpu_milli"`
	MemoryBytes int64 `json:"memory_bytes"`
}

func (s AppSize) sized() bool { return s.Replicas == 0 || (s.CPUMilli > 0 && s.MemoryBytes > 0) }

// AppFootprint is how one planned app change moves declared resources.
type AppFootprint struct {
	App    string  `json:"app"`
	Action Action  `json:"action"`
	Before AppSize `json:"before"`
	After  AppSize `json:"after"`

	tolerations []placement.Toleration
}

// Footprint holds the sized app changes and names those without both limits.
type Footprint struct {
	Apps    []AppFootprint
	Unsized []string
}

// PlanFootprint reads a plan's app changes. It never touches the plan or its hash.
func PlanFootprint(st *State, res []*Resource, p Plan) Footprint {
	// ref: 78f7f144027b
	byKey := make(map[string]*Resource, len(res))
	for _, r := range res {
		byKey[r.Key()] = r
	}
	var out Footprint
	for _, c := range p.Changes {
		if c.Kind != KindApp || (c.Action != ActionCreate && c.Action != ActionUpdate && c.Action != ActionDelete) {
			continue
		}
		f := AppFootprint{App: c.Name, Action: c.Action}
		known := true
		if live := st.apps[c.Name]; live != nil {
			f.Before = sizeFromStore(live.wire.Replicas, live.wire.Resources)
		} else if c.Action != ActionCreate {
			known = false
		}
		if c.Action != ActionDelete {
			r := byKey[c.Key()]
			var want appFields
			if r == nil || r.compose != nil || remarshal(r.Fields, &want) != nil {
				known = false
			} else {
				f.After = f.Before
				if _, ok := r.Fields["replicas"]; ok {
					f.After.Replicas = want.Replicas
				} else if c.Action == ActionCreate {
					f.After.Replicas = 1
				}
				if want.Resources != nil {
					s := sizeFromStore(0, resourcesToStore(want.Resources))
					if s.CPUMilli > 0 {
						f.After.CPUMilli = s.CPUMilli
					}
					if s.MemoryBytes > 0 {
						f.After.MemoryBytes = s.MemoryBytes
					}
				}
				if want.Placement != nil && want.Placement.Tolerations != nil {
					f.tolerations = *want.Placement.Tolerations
				}
			}
		}
		if !known || !f.Before.sized() || !f.After.sized() {
			out.Unsized = append(out.Unsized, c.Name)
			continue
		}
		out.Apps = append(out.Apps, f)
	}
	slices.Sort(out.Unsized)
	return out
}

func sizeFromStore(replicas int, r *store.ServiceResources) AppSize {
	s := AppSize{Replicas: replicas}
	if r != nil {
		s.CPUMilli, s.MemoryBytes = r.NanoCPUs/1e6, r.MemoryBytes
	}
	return s
}

// ProviderDelta is the monthly cost change under one reference rate card.
type ProviderDelta struct {
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	BeforeUSD float64 `json:"before_usd"`
	AfterUSD  float64 `json:"after_usd"`
	DeltaUSD  float64 `json:"delta_usd"`
}

// CapacityCheck says whether the added load finds room; Nodes is for root only.
type CapacityCheck struct {
	Verdict       string   `json:"verdict"`
	Message       string   `json:"message"`
	AddedCPUMilli int64    `json:"added_cpu_milli"`
	AddedMemory   int64    `json:"added_memory_bytes"`
	Nodes         []string `json:"nodes,omitempty"`
}

// PlanEstimate is advice beside a plan; it is never hashed or enforced.
type PlanEstimate struct {
	Apps     []AppFootprint  `json:"apps"`
	Unsized  []string        `json:"unsized,omitempty"`
	Cost     []ProviderDelta `json:"cost"`
	Capacity CapacityCheck   `json:"capacity"`
	Note     string          `json:"note"`
}

// EstimateInput is the live data an estimate needs beyond the footprint.
type EstimateInput struct {
	// Providers are the rate cards in order; Price returns monthly USD per card.
	Providers []ProviderDelta
	Price     func(app string, nanoCPUs, memoryBytes int64) []float64
	Nodes     []placement.Candidate
	Policy    placement.Policy
	// HomeNode maps an app to the node its current replicas run on.
	HomeNode    map[string]string
	NodeDetails bool
}

const planEstimateNote = "Estimate only, not a bill: declared limits against reference rates, and a first fit capacity check that ignores selectors and affinity rules."

// EstimatePlan prices a footprint and checks the added load against nodes.
func EstimatePlan(f Footprint, in EstimateInput) PlanEstimate {
	e := PlanEstimate{Apps: f.Apps, Unsized: f.Unsized, Note: planEstimateNote}
	for i, p := range in.Providers {
		d := ProviderDelta{Key: p.Key, Label: p.Label}
		for _, a := range f.Apps {
			d.BeforeUSD += sizeCost(a.App, a.Before, in, i)
			d.AfterUSD += sizeCost(a.App, a.After, in, i)
		}
		d.DeltaUSD = d.AfterUSD - d.BeforeUSD
		e.Cost = append(e.Cost, d)
	}
	e.Capacity = checkCapacity(f, in)
	return e
}

func sizeCost(app string, s AppSize, in EstimateInput, provider int) float64 {
	if s.Replicas == 0 || in.Price == nil {
		return 0
	}
	n := int64(s.Replicas)
	return in.Price(app, n*s.CPUMilli*1e6, n*s.MemoryBytes)[provider]
}

// checkCapacity places each added replica or resize in turn; freed load is not credited.
func checkCapacity(f Footprint, in EstimateInput) CapacityCheck {
	nodes := slices.Clone(in.Nodes)
	out := CapacityCheck{Verdict: VerdictFits}
	var short []string
	unverified := false
	place := func(app string, need placement.Resources, only string, tol []placement.Toleration) {
		if need.CPUMilli <= 0 && need.MemoryBytes <= 0 {
			return
		}
		out.AddedCPUMilli += need.CPUMilli
		out.AddedMemory += need.MemoryBytes
		best, bestRoom := -1, -1
		for i, c := range nodes {
			if only != "" && c.ID != only {
				continue
			}
			ev := placement.Evaluate(c, placement.Request{Needs: need, Policy: in.Policy, Tolerations: tol})
			if !ev.Eligible {
				continue
			}
			room := 0
			if !ev.Unverified && ev.Headroom != nil {
				room = 1 + *ev.Headroom
			}
			if room > bestRoom {
				best, bestRoom = i, room
			}
		}
		if best < 0 {
			if !slices.Contains(short, app) {
				short = append(short, app)
			}
			return
		}
		unverified = unverified || bestRoom == 0
		nodes[best].Requested = nodes[best].Requested.Add(need)
		if in.NodeDetails && !slices.Contains(out.Nodes, nodes[best].Name) {
			out.Nodes = append(out.Nodes, nodes[best].Name)
		}
	}
	for _, a := range f.Apps {
		kept := min(a.Before.Replicas, a.After.Replicas)
		grow := placement.Resources{CPUMilli: max(a.After.CPUMilli-a.Before.CPUMilli, 0), MemoryBytes: max(a.After.MemoryBytes-a.Before.MemoryBytes, 0)}
		for range kept {
			place(a.App, grow, in.HomeNode[a.App], a.tolerations)
		}
		for range a.After.Replicas - kept {
			place(a.App, placement.Resources{CPUMilli: a.After.CPUMilli, MemoryBytes: a.After.MemoryBytes}, "", a.tolerations)
		}
	}
	added := out.AddedCPUMilli > 0 || out.AddedMemory > 0
	switch {
	case added && len(nodes) == 0:
		out.Verdict, out.Message = VerdictUnknown, "node capacity could not be read"
	case len(short) > 0:
		out.Verdict, out.Message = VerdictShort, "not enough free capacity for: "+strings.Join(short, ", ")
	case len(f.Unsized) > 0:
		subject := fmt.Sprintf("%d apps declare", len(f.Unsized))
		if len(f.Unsized) == 1 {
			subject = "1 app declares"
		}
		out.Verdict, out.Message = VerdictUnknown, subject+" no CPU and memory limits, so fit cannot be claimed"
	case unverified:
		out.Verdict, out.Message = VerdictUnknown, "the node taking the load has not reported its capacity"
	case !added:
		out.Message = "the plan adds no load"
	default:
		out.Message = "the added load fits in free capacity"
	}
	return out
}
