// Package api is the plain-struct contract between the server and a pluggable decision engine.
// No store handles, callbacks or secrets cross this boundary.
package api

import "context"

// Source values name who supplied the deciders.
const (
	SourceCommunity = "community"
	SourceOfficial  = "official"
)

// Candidate is part of the decider contract.
type Candidate struct {
	NodeID string
	Local  bool
	Labels map[string]string
	FreeMB int64
	// Detail fields are set when the caller supplies full scheduling facts.
	Name        string
	Schedulable bool
	Online      bool
	RelayOnly   bool
	Load        int
	Capacity    PlaceCapacity
	Requested   PlaceResources
	Taints      []PlaceTaint
	Workloads   []map[string]string
}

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

// PlaceDetail carries the full scheduling request next to the simple fields.
type PlaceDetail struct {
	Selector    map[string]string
	Exclude     string
	Prefer      string
	Needs       PlaceResources
	Policy      PlacePolicy
	Peers       []string
	Tolerations []PlaceToleration
	Affinity    PlaceAffinity
}

// PlaceRequest is part of the decider contract.
type PlaceRequest struct {
	ResourceID string
	NeedMB     int64
	Candidates []Candidate
	// Detail is optional; when set the decider applies full scheduling rules.
	Detail *PlaceDetail
}

// Evaluation is part of the decider contract.
type Evaluation struct {
	NodeID   string
	Eligible bool
	Score    float64
	Reasons  []string
	// Reason and CapacityBlocked explain a rejection under full scheduling rules.
	Reason          string
	CapacityBlocked bool
}

// PlaceResult is part of the decider contract.
type PlaceResult struct{ Evaluations []Evaluation }

// SimRequest is part of the decider contract.
type SimRequest struct{ Place PlaceRequest }

// SimResult is part of the decider contract.
type SimResult struct{ Result PlaceResult }

// NodeSnapshot is part of the decider contract.
type NodeSnapshot struct {
	NodeID     string
	Healthy    bool
	PriorState string
	Resources  []string
}

// NodeVerdict is part of the decider contract.
type NodeVerdict struct {
	NextState string
	Healthy   bool
	Actions   []string
	Reasons   []string
}

// EvacRequest is part of the decider contract.
type EvacRequest struct {
	Node       NodeSnapshot
	Candidates []Candidate
}

// EvacStep is part of the decider contract.
type EvacStep struct {
	ResourceID string
	TargetNode string
	Hold       bool
	Fence      bool
}

// EvacPlan is part of the decider contract.
type EvacPlan struct {
	Steps   []EvacStep
	Reasons []string
}

// DrainRequest is part of the decider contract.
type DrainRequest struct {
	NodeID    string
	Resources []string
}

// DrainPlan is part of the decider contract.
type DrainPlan struct {
	Order   []string
	Reasons []string
}

// ScaleInRequest is part of the decider contract.
type ScaleInRequest struct {
	Nodes []NodeSnapshot
}

// ScaleInPlan is part of the decider contract.
type ScaleInPlan struct {
	RemoveNodeIDs []string
	Reasons       []string
}

// CapacityRequest is part of the decider contract.
type CapacityRequest struct {
	NodeID     string
	UsedPct    float64
	Thresholds map[string]float64
}

// CapacityVerdict is part of the decider contract.
type CapacityVerdict struct {
	Band    string
	Reasons []string
}

// MeshSnapshot is part of the decider contract.
type MeshSnapshot struct{ Nodes []NodeSnapshot }

// MeshPath is part of the decider contract.
type MeshPath struct{ From, To, Via string }

// MeshPlan is part of the decider contract.
type MeshPlan struct{ Paths []MeshPath }

// DiagnoseInput is part of the decider contract.
type DiagnoseInput struct {
	ResourceID string
	ErrorCode  string
	LogTail    []string
	Facts      map[string]string
	// Structured signals; secrets are masked before they cross the boundary.
	Attempt    *DiagAttempt
	Conditions []DiagCondition
	Crashloop  *DiagCrashloop
	Observed   DiagFacts
}

// DiagAttempt is the deploy attempt signal.
type DiagAttempt struct{ Status, Error string }

// DiagCondition is one reconcile condition.
type DiagCondition struct{ Type, Status, Reason, Message string }

// DiagCrashloop is a crashloop rule's evaluation state.
type DiagCrashloop struct {
	Firing                bool
	RestartCount          int
	RestartCountThreshold int
	RestartWindow         string
}

// DiagFacts are structured observations about the app and its container.
type DiagFacts struct {
	Port                 int
	HealthPath           string
	MemoryBytes          int64
	OOMFactor            float64
	HasExit              bool
	ExitCode             int
	OOMKilled            bool
	NodeArch             string
	ListeningPorts       []int
	ExposedPorts         []int
	EnvKeys              []string
	BuildFailed          bool
	BuildType            string
	BuildPath            string
	DockerfileCandidates []string
}

// DiagSignal is evidence tied to the text it was read from.
type DiagSignal struct{ Source, Excerpt string }

// DiagChange is one concrete setting change inside a fix.
type DiagChange struct {
	Field      string
	From       string
	To         string
	NeedsInput bool
}

// DiagFix is one numbered remedy for a cause.
type DiagFix struct {
	N        int
	Label    string
	Kind     string
	Changes  []DiagChange
	Hint     string
	Redeploy bool
}

// DiagCause is one ranked cause with evidence and fixes.
type DiagCause struct {
	Code        string
	Title       string
	Explanation string
	Confidence  string
	Evidence    []DiagSignal
	Fixes       []DiagFix
}

// Diagnosis is part of the decider contract.
type Diagnosis struct {
	Code    string
	Summary string
	Causes  []string
	Basic   bool
	// Detail carries the structured result for callers that render it.
	Explanation string
	Suggestion  string
	Confidence  string
	Signals     []DiagSignal
	CauseList   []DiagCause
}

// FixProposal is part of the decider contract.
type FixProposal struct {
	ID      string
	Title   string
	Command string
}

// PairRequest is part of the decider contract.
type PairRequest struct {
	DeviceName string
	Abilities  []string
	// Platform and TTLSecs are the caller's ceiling; a decider may only narrow them.
	Platform string
	TTLSecs  int64
}

// PairDecision is part of the decider contract.
type PairDecision struct {
	Allowed   bool
	Abilities []string
	TTLSecs   int64
	StepUp    bool
	Reason    string
}

// SessionFacts is part of the decider contract.
type SessionFacts struct {
	DeviceID  string
	AgeSecs   int64
	Anomalies []string
}

// SessionDecision is part of the decider contract.
type SessionDecision struct {
	Refresh bool
	Revoke  bool
	Review  bool
	Reason  string
}

// EnrollFacts is part of the decider contract.
type EnrollFacts struct {
	Kind        string // "node" or "builder"
	Fingerprint string
	Labels      map[string]string
	NodeName    string
}

// TrustVerdict is part of the decider contract.
type TrustVerdict struct {
	Outcome string // accept, quarantine or reject
	Reason  string
}

// Trust outcomes returned by EnrollTrust.
const (
	TrustAccept     = "accept"
	TrustQuarantine = "quarantine"
	TrustReject     = "reject"
)

// Placement is part of the decider contract.
type Placement interface {
	Rank(ctx context.Context, r PlaceRequest) (PlaceResult, error)
	Simulate(ctx context.Context, r SimRequest) (SimResult, error)
}

// Failover is part of the decider contract.
type Failover interface {
	JudgeNode(ctx context.Context, s NodeSnapshot) (NodeVerdict, error)
	PlanEvacuation(ctx context.Context, r EvacRequest) (EvacPlan, error)
	PlanDrain(ctx context.Context, r DrainRequest) (DrainPlan, error)
	PlanScaleIn(ctx context.Context, r ScaleInRequest) (ScaleInPlan, error)
	JudgeCapacity(ctx context.Context, r CapacityRequest) (CapacityVerdict, error)
}

// Mesh is part of the decider contract.
type Mesh interface {
	PlanPaths(ctx context.Context, s MeshSnapshot) (MeshPlan, error)
}

// DiagnosisEngine is part of the decider contract.
type DiagnosisEngine interface {
	Diagnose(ctx context.Context, in DiagnoseInput) (Diagnosis, error)
	ProposeFixes(ctx context.Context, in DiagnoseInput) ([]FixProposal, error)
}

// Mobile is part of the decider contract.
type Mobile interface {
	DecidePairing(ctx context.Context, r PairRequest) (PairDecision, error)
	DecideSession(ctx context.Context, r SessionFacts) (SessionDecision, error)
}

// EnrollTrust is part of the decider contract.
type EnrollTrust interface {
	Decide(ctx context.Context, f EnrollFacts) (TrustVerdict, error)
}

// Deciders bundles every pluggable decision point; Source says who supplied it.
// Deciders is part of the decider contract.
type Deciders struct {
	Placement Placement
	Failover  Failover
	Mesh      Mesh
	Diagnosis DiagnosisEngine
	Mobile    Mobile
	Trust     EnrollTrust
	Source    string
}

// ref: 38379d7cbbbf
