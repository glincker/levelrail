package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/coreapi/wire"
	"github.com/glincker/levelrail/internal/core/builtin"
)

// ProtocolMajor and ProtocolMinor are the wire version this server speaks; MinProtocolMinor is the
// oldest minor it accepts, so a 1.0 engine keeps working and the 1.1 fields read as absent.
const (
	ProtocolMajor    = api.ProtocolMajor
	ProtocolMinor    = api.ProtocolMinor
	MinProtocolMinor = 0
)

// Compatible reports whether the engine's explicit protocol fields are supported. A zero major
// means the engine did not state one and is rejected.
func Compatible(major, minor int32) bool {
	// ref: a109d2a98f2a
	return major == ProtocolMajor && minor >= MinProtocolMinor
}

// errUnimplemented marks a method the engine does not implement so the caller can use built-in.
var errUnimplemented = errors.New("engine method not implemented")

// Client implements the decider interfaces over gRPC. Once the engine is lost it freezes
// failover decisions, falls back to built-in diagnosis and fails closed for trust and mobile.
type Client struct {
	timeout   time.Duration
	up        atomic.Bool
	offered   map[string]bool
	stats     usage
	fb        api.Deciders
	placement corev1.PlacementServiceClient
	failover  corev1.FailoverServiceClient
	mesh      corev1.MeshServiceClient
	diagnosis corev1.DiagnosisServiceClient
	mobile    corev1.MobileServiceClient
	trust     corev1.TrustServiceClient
}

// NewClient wraps a connected engine. services is the Hello service list; empty grants nothing.
func NewClient(cc grpc.ClientConnInterface, services []string, callTimeout time.Duration) *Client {
	c := &Client{
		timeout:   callTimeout,
		offered:   map[string]bool{},
		fb:        builtin.New(),
		placement: corev1.NewPlacementServiceClient(cc),
		failover:  corev1.NewFailoverServiceClient(cc),
		mesh:      corev1.NewMeshServiceClient(cc),
		diagnosis: corev1.NewDiagnosisServiceClient(cc),
		mobile:    corev1.NewMobileServiceClient(cc),
		trust:     corev1.NewTrustServiceClient(cc),
	}
	for _, s := range services {
		c.offered[serviceKey(s)] = true
	}
	c.up.Store(true)
	return c
}

// serviceKey reduces "levelrail.core.v1.PlacementService" or "Placement" to "placement".
func serviceKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSuffix(s, "service")
}

// Deciders returns the set to install with Set.
func (c *Client) Deciders() api.Deciders {
	return api.Deciders{Placement: c, Failover: c, Mesh: c, Diagnosis: c, Mobile: c, Trust: c, Source: api.SourceExternal}
}

// SetUp marks the engine reachable or lost.
func (c *Client) SetUp(up bool) { c.up.Store(up) }

// Up reports whether the engine is currently reachable.
func (c *Client) Up() bool { return c.up.Load() }

// has says whether the engine offers a service; a method it lacks uses the built-in decider.
func (c *Client) has(svc string) bool { return c.offered[svc] }

func invoke[T any](ctx context.Context, c *Client, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if !c.up.Load() {
		return zero, ErrPaused
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	v, err := fn(ctx)
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			return zero, errUnimplemented
		}
		return zero, fmt.Errorf("%w: %s", ErrPaused, status.Code(err))
	}
	return v, nil
}

// Rank asks the engine to order candidates.
func (c *Client) Rank(ctx context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	if !c.has("placement") {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Rank(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.PlaceResult, error) {
		return c.placement.Rank(ctx, wire.ToPlaceRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Rank(ctx, r)
	}
	if err != nil {
		c.stats.note("placement", OutcomeRefused)
		return api.PlaceResult{}, err
	}
	c.stats.note("placement", OutcomeEngine)
	return wire.FromPlaceResult(p), nil
}

// Spread asks the engine to pick one node.
func (c *Client) Spread(ctx context.Context, r api.PlaceRequest) (api.Pick, error) {
	if !c.has("placement") {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Spread(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.Pick, error) {
		return c.placement.Spread(ctx, wire.ToPlaceRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Spread(ctx, r)
	}
	if err != nil {
		c.stats.note("placement", OutcomeRefused)
		return api.Pick{}, err
	}
	c.stats.note("placement", OutcomeEngine)
	return wire.FromPick(p), nil
}

// Check asks the engine to judge the single candidate.
func (c *Client) Check(ctx context.Context, r api.PlaceRequest) (api.Evaluation, error) {
	if !c.has("placement") {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Check(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.Evaluation, error) {
		return c.placement.Check(ctx, wire.ToPlaceRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Check(ctx, r)
	}
	if err != nil {
		c.stats.note("placement", OutcomeRefused)
		return api.Evaluation{}, err
	}
	c.stats.note("placement", OutcomeEngine)
	return wire.FromEvaluation(p), nil
}

// Simulate asks the engine for a what-if placement.
func (c *Client) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	if !c.has("placement") {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Simulate(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.SimResult, error) {
		return c.placement.Simulate(ctx, wire.ToSimRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("placement", OutcomeFellBack)
		return c.fb.Placement.Simulate(ctx, r)
	}
	if err != nil {
		c.stats.note("placement", OutcomeRefused)
		return api.SimResult{}, err
	}
	c.stats.note("placement", OutcomeEngine)
	return wire.FromSimResult(p), nil
}

// JudgeNode freezes on failure: the prior phase is kept and nothing is acted on.
func (c *Client) JudgeNode(ctx context.Context, f api.NodeFacts) (api.NodeVerdict, error) {
	if !c.has("failover") {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.JudgeNode(ctx, f)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.NodeVerdict, error) {
		return c.failover.JudgeNode(ctx, wire.ToNodeFacts(f))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.JudgeNode(ctx, f)
	}
	if err != nil {
		c.stats.note("failover", OutcomeRefused)
		return api.NodeVerdict{Phase: f.Phase}, nil
	}
	c.stats.note("failover", OutcomeEngine)
	return wire.FromNodeVerdict(p), nil
}

// PlanEvacuation returns ErrPaused while the engine is lost so no resource is moved.
func (c *Client) PlanEvacuation(ctx context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	if !c.has("failover") {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanEvacuation(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.EvacPlan, error) {
		return c.failover.PlanEvacuation(ctx, wire.ToEvacRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanEvacuation(ctx, r)
	}
	if err != nil {
		c.stats.note("failover", OutcomeRefused)
		return api.EvacPlan{}, err
	}
	c.stats.note("failover", OutcomeEngine)
	return wire.FromEvacPlan(p), nil
}

// PlanDrain returns ErrPaused while the engine is lost so the drain retries later.
func (c *Client) PlanDrain(ctx context.Context, r api.DrainRequest) (api.DrainPlan, error) {
	if !c.has("failover") {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanDrain(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.DrainPlan, error) {
		return c.failover.PlanDrain(ctx, wire.ToDrainRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanDrain(ctx, r)
	}
	if err != nil {
		c.stats.note("failover", OutcomeRefused)
		return api.DrainPlan{}, err
	}
	c.stats.note("failover", OutcomeEngine)
	return wire.FromDrainPlan(p), nil
}

// PlanScaleIn freezes on failure: no node is offered for removal.
func (c *Client) PlanScaleIn(ctx context.Context, r api.ScaleInRequest) (api.ScaleInPlan, error) {
	if !c.has("failover") {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanScaleIn(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.ScaleInPlan, error) {
		return c.failover.PlanScaleIn(ctx, wire.ToScaleInRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PlanScaleIn(ctx, r)
	}
	if err != nil {
		c.stats.note("failover", OutcomeRefused)
		return api.ScaleInPlan{}, nil
	}
	c.stats.note("failover", OutcomeEngine)
	return wire.FromScaleInPlan(p), nil
}

// PickTarget returns ErrPaused while the engine is lost so nothing is placed.
func (c *Client) PickTarget(ctx context.Context, r api.TargetRequest) (api.Target, error) {
	if !c.has("failover") {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PickTarget(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.Target, error) {
		return c.failover.PickTarget(ctx, wire.ToTargetRequest(r))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("failover", OutcomeFellBack)
		return c.fb.Failover.PickTarget(ctx, r)
	}
	if err != nil {
		c.stats.note("failover", OutcomeRefused)
		return api.Target{}, err
	}
	c.stats.note("failover", OutcomeEngine)
	return wire.FromTarget(p), nil
}

// PlanPaths freezes on failure: no path changes.
func (c *Client) PlanPaths(ctx context.Context, s api.MeshSnapshot) (api.MeshPlan, error) {
	if !c.has("mesh") {
		c.stats.note("mesh", OutcomeFellBack)
		return c.fb.Mesh.PlanPaths(ctx, s)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.MeshPlan, error) {
		return c.mesh.PlanPaths(ctx, wire.ToMeshSnapshot(s))
	})
	if errors.Is(err, errUnimplemented) {
		c.stats.note("mesh", OutcomeFellBack)
		return c.fb.Mesh.PlanPaths(ctx, s)
	}
	if err != nil {
		c.stats.note("mesh", OutcomeRefused)
		return api.MeshPlan{}, nil
	}
	c.stats.note("mesh", OutcomeEngine)
	return wire.FromMeshPlan(p), nil
}

// Diagnose falls back to the built-in diagnosis when the engine does not answer.
func (c *Client) Diagnose(ctx context.Context, in api.DiagnoseInput) (api.Diagnosis, error) {
	if !c.has("diagnosis") {
		c.stats.note("diagnosis", OutcomeFellBack)
		return c.fb.Diagnosis.Diagnose(ctx, in)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.Diagnosis, error) {
		return c.diagnosis.Diagnose(ctx, wire.ToDiagnoseInput(in))
	})
	if err != nil {
		c.stats.note("diagnosis", OutcomeFellBack)
		return c.fb.Diagnosis.Diagnose(ctx, in)
	}
	c.stats.note("diagnosis", OutcomeEngine)
	return wire.FromDiagnosis(p), nil
}

// DiagnoseMany answers every input in one call, with the same fallback as Diagnose.
func (c *Client) DiagnoseMany(ctx context.Context, in []api.DiagnoseInput) ([]api.Diagnosis, error) {
	if !c.has("diagnosis") {
		c.stats.note("diagnosis", OutcomeFellBack)
		return c.fb.Diagnosis.DiagnoseMany(ctx, in)
	}
	req := &corev1.DiagnoseManyRequest{Inputs: make([]*corev1.DiagnoseInput, len(in))}
	for i, x := range in {
		req.Inputs[i] = wire.ToDiagnoseInput(x)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.DiagnoseManyResponse, error) {
		return c.diagnosis.DiagnoseMany(ctx, req)
	})
	if err != nil || len(p.GetDiagnoses()) != len(in) {
		c.stats.note("diagnosis", OutcomeFellBack)
		return c.fb.Diagnosis.DiagnoseMany(ctx, in)
	}
	out := make([]api.Diagnosis, len(in))
	for i, d := range p.GetDiagnoses() {
		out[i] = wire.FromDiagnosis(d)
	}
	c.stats.note("diagnosis", OutcomeEngine)
	return out, nil
}

// DecidePairing fails closed: no pairing is allowed without an answer.
func (c *Client) DecidePairing(ctx context.Context, r api.PairRequest) (api.PairDecision, error) {
	if !c.has("mobile") {
		c.stats.note("mobile", OutcomeFellBack)
		return c.fb.Mobile.DecidePairing(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.PairDecision, error) {
		return c.mobile.DecidePairing(ctx, wire.ToPairRequest(r))
	})
	if err != nil {
		c.stats.note("mobile", OutcomeRefused)
		return api.PairDecision{Reason: "decision engine unavailable"}, nil
	}
	c.stats.note("mobile", OutcomeEngine)
	return wire.FromPairDecision(p), nil
}

// DecideSession fails closed: no refresh, and the session is flagged for review.
func (c *Client) DecideSession(ctx context.Context, r api.SessionFacts) (api.SessionDecision, error) {
	if !c.has("mobile") {
		c.stats.note("mobile", OutcomeFellBack)
		return c.fb.Mobile.DecideSession(ctx, r)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.SessionDecision, error) {
		return c.mobile.DecideSession(ctx, wire.ToSessionFacts(r))
	})
	if err != nil {
		c.stats.note("mobile", OutcomeRefused)
		return api.SessionDecision{Review: true, Reason: "decision engine unavailable"}, nil
	}
	c.stats.note("mobile", OutcomeEngine)
	return wire.FromSessionDecision(p), nil
}

// Decide fails closed: new enrollment is rejected without an answer. Callers must not consult it
// for nodes that are already enrolled.
func (c *Client) Decide(ctx context.Context, f api.EnrollFacts) (api.TrustVerdict, error) {
	if !c.has("trust") {
		c.stats.note("trust", OutcomeFellBack)
		return c.fb.Trust.Decide(ctx, f)
	}
	p, err := invoke(ctx, c, func(ctx context.Context) (*corev1.TrustVerdict, error) {
		return c.trust.Decide(ctx, wire.ToEnrollFacts(f))
	})
	if err != nil {
		c.stats.note("trust", OutcomeRefused)
		return api.TrustVerdict{Outcome: api.TrustReject, Reason: "decision engine unavailable"}, nil
	}
	c.stats.note("trust", OutcomeEngine)
	return wire.FromTrustVerdict(p), nil
}
