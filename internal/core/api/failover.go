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
}

// EvacRequest asks what a node failure means for each resource on it.
type EvacRequest struct {
	NodeID    string
	Resources []EvacResource
}

// EvacStep classifies one resource. Targets are chosen and checked by the server, never here.
type EvacStep struct {
	Kind   string
	Name   string
	Class  string
	Reason string
}

// EvacPlan has one step per requested resource.
type EvacPlan struct{ Steps []EvacStep }
