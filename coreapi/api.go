// Package api is the plain-struct contract between the server and a pluggable decision engine.
// No store handles, callbacks or secrets cross this boundary. The link role in link.go is the one exception.
package api

import "context"

// Source values name who supplied the deciders.
const (
	SourceBuiltin  = "builtin"
	SourceExternal = "external"
)

// NodeSnapshot is part of the decider contract.
type NodeSnapshot struct {
	NodeID     string
	Healthy    bool
	PriorState string
	Resources  []string
}

// DrainRequest is part of the decider contract.
type DrainRequest struct {
	NodeID    string
	Resources []string
	// Items carries one placement request per resource; the server accounts for load between calls.
	Items []DrainItem
}

// DrainPlan is part of the decider contract.
type DrainPlan struct {
	Order   []string
	Reasons []string
	// Steps has one entry per requested item. Targets are checked by the server before it moves anything.
	Steps []DrainStep
}

// ScaleInRequest is part of the decider contract.
type ScaleInRequest struct {
	Nodes            []NodeSnapshot
	IdleThresholdMin int
	Facts            []ScaleInNode
}

// ScaleInPlan is part of the decider contract.
type ScaleInPlan struct {
	RemoveNodeIDs []string
	Reasons       []string
	// Candidates are nodes the server may report as removable; it re-checks each one.
	Candidates []ScaleInCandidate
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
	// LogTail and every message below are masked before they cross the boundary.
	LogTail    []string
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
	Causes []string
	// Detail carries the structured result for callers that render it.
	Explanation string
	Suggestion  string
	Confidence  string
	Signals     []DiagSignal
	CauseList   []DiagCause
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

// Failover is part of the decider contract.
type Failover interface {
	JudgeNode(ctx context.Context, f NodeFacts) (NodeVerdict, error)
	PlanEvacuation(ctx context.Context, r EvacRequest) (EvacPlan, error)
	PlanDrain(ctx context.Context, r DrainRequest) (DrainPlan, error)
	PlanScaleIn(ctx context.Context, r ScaleInRequest) (ScaleInPlan, error)
	// PickTarget chooses where one resource goes when no target was named.
	PickTarget(ctx context.Context, r TargetRequest) (Target, error)
}

// Mesh is part of the decider contract.
type Mesh interface {
	PlanPaths(ctx context.Context, s MeshSnapshot) (MeshPlan, error)
}

// DiagnosisEngine is part of the decider contract.
type DiagnosisEngine interface {
	Diagnose(ctx context.Context, in DiagnoseInput) (Diagnosis, error)
	// DiagnoseMany answers every input in order, so list views make one call.
	DiagnoseMany(ctx context.Context, in []DiagnoseInput) ([]Diagnosis, error)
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

// PostureFinding is one detected exposure finding; Severity is info, warn or critical.
type PostureFinding struct{ ID, Severity string }

// PostureFacts are the findings a posture scorer weighs into one score.
type PostureFacts struct{ Findings []PostureFinding }

// PostureScorer turns findings into a 0 to 100 score where 100 is fully protected.
type PostureScorer interface {
	ScorePosture(ctx context.Context, f PostureFacts) (int, error)
}

// Canary verdict actions. Anything else is treated as hold by the caller.
const (
	CanaryHold     = "hold"
	CanaryAdvance  = "advance"
	CanaryPromote  = "promote"
	CanaryRollback = "rollback"
)

// CanarySample is one release's traffic over the current window; Latency holds the histogram bucket counts.
type CanarySample struct {
	Requests, Errors uint64
	Latency          []uint64
}

// CanaryFacts is one staged-canary observation. PauseSecs holds the hold time per stage, -1 meaning an operator advances it.
type CanaryFacts struct {
	Stage             int
	StageWeights      []int
	PauseSecs         []int64
	ElapsedSecs       int64
	Canary, Baseline  CanarySample
	HealthFailures    uint64
	AlertFiring       bool
	AlertRuleID       string
	MaxErrorRate      float64
	MaxP95Ratio       float64
	MinRequests       uint64
	P95FloorMS        float64
	MaxHealthFailures uint64
}

// CanaryVerdict is the judge's call for one tick with the reason shown to the operator.
type CanaryVerdict struct{ Action, Reason string }

// RolloutJudge decides whether a staged canary holds, advances, promotes or rolls back.
type RolloutJudge interface {
	JudgeCanary(ctx context.Context, f CanaryFacts) (CanaryVerdict, error)
}

// SleepFacts is one idle app the scheduler would stop. Every hard hold (deploy, open connections, cooldown) is already applied.
type SleepFacts struct {
	App                string
	IdleSecs           int64
	WindowSecs         int64
	RequestsLastWindow uint64
	WakeCount7d        int
	WakeP95Ms          int64
	// Hour and Weekday are in UTC so a schedule window can be judged without a clock.
	Hour, Weekday int
}

// SleepVerdict is Sleep or Stay with a reason shown in the app's history.
type SleepVerdict struct {
	Sleep  bool
	Reason string
}

// SleepPolicy decides whether an idle app is stopped now; an error keeps it awake.
type SleepPolicy interface {
	DecideSleep(ctx context.Context, f SleepFacts) (SleepVerdict, error)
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
	// Posture is optional; an unset member falls back to the built-in scorer.
	Posture PostureScorer
	// Rollout is optional; an unset member falls back to the built-in canary judge.
	Rollout RolloutJudge
	// Sleep is optional; an unset member falls back to the built-in idle timeout rule.
	Sleep  SleepPolicy
	Source string
}

// ref: 38379d7cbbbf

// Decision contract protocol. Minor 1 added evacuation priority, needs and target capacity and
// the drain order and reasons; minor 2 added the placement spread weights; minor 3 added candidate reachability; minor 4 added the optional canary rollout judge; minor 5 added the optional sleep policy; minor 6 added node and image CPU types; minor 7 added the link role. An older engine omits
// or ignores them and callers treat them as absent.
const (
	ProtocolMajor = 1
	ProtocolMinor = 7
)

// ref: 0b0c68ee4839
