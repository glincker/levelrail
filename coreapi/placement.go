package api

import "context"

// Candidate is part of the decider contract.
type Candidate struct {
	NodeID      string
	Name        string
	Labels      map[string]string
	Schedulable bool
	Online      bool
	RelayOnly   bool
	Load        int
	Capacity    PlaceCapacity
	Requested   PlaceResources
	Taints      []PlaceTaint
	Workloads   []LabelSet
	// Unreachable marks a node the control plane has no traffic path to (mesh off, no tunnel).
	Unreachable bool
	// Arch is the node's CPU type (amd64, arm64), protocol 1.6; empty means unknown and never blocks.
	Arch string
}

// LabelSet is the labels of one workload already on a node.
type LabelSet struct{ Labels map[string]string }

// PlaceAmount is a measured quantity; Known is false when never reported.
type PlaceAmount struct {
	Value int64
	Known bool
}

// PlaceCapacity is what a node reports about itself.
type PlaceCapacity struct{ CPUMilli, MemoryBytes, DiskTotalBytes, DiskFreeBytes PlaceAmount }

// PlaceResources is a workload's requests.
type PlaceResources struct{ CPUMilli, MemoryBytes, DiskBytes int64 }

// PlacePolicy is the operator's overcommit and headroom setting.
type PlacePolicy struct {
	CPUOvercommitPercent    int
	MemoryOvercommitPercent int
	MinFreeDiskPercent      int
	RejectUnknown           bool
	ScoreMode               string
	// Failure domain spread weights, protocol 1.2. Nil means 1 and 0 turns the preference off.
	RegionSpreadWeight   *int
	ProviderSpreadWeight *int
}

// PlaceTaint repels workloads that do not tolerate it.
type PlaceTaint struct{ Key, Value, Effect string }

// PlaceToleration lets a workload ignore matching taints.
type PlaceToleration struct{ Key, Operator, Value, Effect string }

// PlaceTerm is one label match term.
type PlaceTerm struct {
	Key    string
	Op     string
	Values []string
}

// PlaceWeightedTerm is a node preference.
type PlaceWeightedTerm struct {
	Weight int
	Term   PlaceTerm
}

// PlaceWorkloadTerm selects other workloads within a topology.
type PlaceWorkloadTerm struct {
	Match    []PlaceTerm
	Topology string
	Weight   int
}

// PlaceAffinity is a workload's optional placement rules.
type PlaceAffinity struct {
	NodeRequired  []PlaceTerm
	NodePreferred []PlaceWeightedTerm
	Together      []PlaceWorkloadTerm
	Apart         []PlaceWorkloadTerm
}

// PlaceRequest is part of the decider contract: the candidates plus the full scheduling request.
type PlaceRequest struct {
	Candidates  []Candidate
	Selector    map[string]string
	Exclude     string
	Prefer      string
	Needs       PlaceResources
	Policy      PlacePolicy
	Peers       []string
	Tolerations []PlaceToleration
	Affinity    PlaceAffinity
	// ImageArchs are the CPU types the image runs on, protocol 1.6; empty means unknown and never blocks.
	ImageArchs []string
}

// PlaceDimension is one resource's fit on a node; unknown values carry Known false.
type PlaceDimension struct {
	Name        string
	Allocatable PlaceAmount
	Requested   int64
	Need        int64
	Free        PlaceAmount
	Shortfall   int64
}

// Evaluation is part of the decider contract: how one node fared for one request.
type Evaluation struct {
	NodeID           string
	Name             string
	Zone             string
	Region           string
	Provider         string
	Eligible         bool
	Reason           string
	CapacityBlocked  bool
	Unverified       bool
	HeadroomKnown    bool
	HeadroomPermille int
	Load             int
	Dimensions       []PlaceDimension
	SoftTaints       int
	AffinityScore    int
}

// Pick is the outcome of a spread decision. An empty NodeID means no node was eligible and Refusal says why.
type Pick struct {
	NodeID     string
	Why        string
	Refusal    string
	Warnings   []string
	Considered []Evaluation
}

// PlaceResult is part of the decider contract.
type PlaceResult struct{ Evaluations []Evaluation }

// SimRequest is part of the decider contract.
type SimRequest struct {
	Place PlaceRequest
	// Count asks for that many replicas placed one after another; zero or one is a plain ranking.
	Count int
}

// SimResult is part of the decider contract.
type SimResult struct {
	Result PlaceResult
	// Picks has one entry per requested replica when Count is above one.
	Picks []Pick
}

// Placement is part of the decider contract.
type Placement interface {
	Rank(ctx context.Context, r PlaceRequest) (PlaceResult, error)
	// Spread picks one node; Check judges the single candidate in r.
	Spread(ctx context.Context, r PlaceRequest) (Pick, error)
	Check(ctx context.Context, r PlaceRequest) (Evaluation, error)
	Simulate(ctx context.Context, r SimRequest) (SimResult, error)
}

// ref: b5d6a765047b

// ref: 38fa6b1dc7bf
