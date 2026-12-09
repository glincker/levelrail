package api

// NodeFacts is what a judge sees about one unreachable or returning node. Durations are
// nanoseconds, and the server keeps the stored state: Phase is the prior phase.
type NodeFacts struct {
	NodeID            string
	OS                string
	SilentNanos       int64
	Seen              bool
	Mode              string
	GraceNanos        int64
	Phase             string
	HasState          bool
	RecoveringNanos   int64
	RecoveryHoldNanos int64
	AllFenced         bool
}

// NodeVerdict is the typed answer: the next phase (empty means no failure state), whether the
// server may move resources now, whether to clear the state, and a reason for a new state.
type NodeVerdict struct {
	Phase  string
	Act    bool
	Clear  bool
	Reason string
}

// EvacResource is one app or database on the node.
type EvacResource struct {
	Kind    string
	Name    string
	Volumes []string
	// Priority is the operator's rank for this workload, higher first; zero when unset.
	// Needs is what it asks for. Both are absent from a protocol 1.0 sender.
	Priority int
	Needs    PlaceResources
}

// EvacRequest asks what a node failure means for each resource on it. Targets are the healthy
// nodes with their reported capacity and what is already requested on them, so a decider can
// check room; Policy is the operator's overcommit policy. Both are empty from a 1.0 sender, and
// an empty Targets means no capacity check.
type EvacRequest struct {
	NodeID    string
	Resources []EvacResource
	Targets   []Candidate
	Policy    PlacePolicy
}

// EvacStep classifies one resource. Targets are chosen and checked by the server, never here.
type EvacStep struct {
	Kind   string
	Name   string
	Class  string
	Reason string
}

// EvacPlan has one step per requested resource. The step order is the order the server works
// through them.
type EvacPlan struct{ Steps []EvacStep }

// DrainItem is one resource a drain must place.
type DrainItem struct {
	Kind  string
	Name  string
	Place PlaceRequest
}

// DrainStep is the answer for one drain item. Target is empty when Blocked.
type DrainStep struct {
	Kind    string
	Name    string
	Target  string
	Blocked bool
	Reason  string
	Pick    Pick
}

// TargetRequest asks for one resource's destination. DatabaseNodes lists the nodes of the
// databases the resource uses, already excluding the node it leaves.
type TargetRequest struct {
	Kind          string
	Name          string
	From          string
	Place         PlaceRequest
	DatabaseNodes []string
}

// Target is the typed answer to a TargetRequest. Followed is true when the node was chosen to sit
// next to a database; Pick carries the evaluations of a spread choice.
type Target struct {
	NodeID   string
	Followed bool
	Blocked  bool
	Reason   string
	Pick     Pick
}

// ScaleInNode is one node as a scale-in decider sees it. Busy nodes run workloads.
type ScaleInNode struct {
	ID           string
	Name         string
	Pools        []string
	IdleMin      int
	Busy         bool
	Provisioned  bool
	ControlPlane bool
	HoldsVolumes bool
	AutoscaleOn  bool
	MonthlyPrice float64
}

// ScaleInCandidate names one node a scale-in may report.
type ScaleInCandidate struct {
	NodeID string
	Pool   string
	Reason string
}

// ref: 7ce0f8fe3565
