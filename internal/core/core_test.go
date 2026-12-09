package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/core/fakecore"
)

func TestCoreRegistryDefaultsAndFake(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	d := core.Get()
	if d.Source != api.SourceBuiltin {
		t.Fatalf("source %q", d.Source)
	}
	req := api.PlaceRequest{Candidates: []api.Candidate{{NodeID: "a", Schedulable: true, Online: true}, {NodeID: "b", Online: true}}}
	res, _ := d.Placement.Rank(ctx, req)
	if !res.Evaluations[0].Eligible || res.Evaluations[1].Eligible {
		t.Fatalf("builtin placement %+v", res)
	}
	if v, _ := d.Trust.Decide(ctx, api.EnrollFacts{Kind: "node"}); v.Outcome != api.TrustAccept {
		t.Fatalf("node trust %+v", v)
	}
	if v, _ := d.Trust.Decide(ctx, api.EnrollFacts{Kind: "builder"}); v.Outcome != api.TrustAccept {
		t.Fatalf("builder trust %+v", v)
	}
	core.Set(api.Deciders{Placement: fakecore.New().Placement})
	d = core.Get()
	res, _ = d.Placement.Rank(ctx, req)
	if res.Evaluations[0].NodeID != "a" || !res.Evaluations[0].Eligible || res.Evaluations[1].Eligible {
		t.Fatalf("fake placement %+v", res)
	}
	if d.Trust == nil || d.Source != api.SourceBuiltin {
		t.Fatalf("fallback members %+v", d.Source)
	}
}

func TestFailingTrustAndMobileDecidersFailClosed(t *testing.T) {
	core.Set(api.Deciders{Trust: errTrust{}, Mobile: errMobile{}})
	defer core.Reset()
	if v := core.DecideEnroll(context.Background(), api.EnrollFacts{Kind: "node"}); v.Outcome == api.TrustAccept {
		t.Fatalf("trust error accepted: %+v", v)
	}
	if d := core.DecidePair(context.Background(), api.PairRequest{Abilities: []string{"read"}}); d.Allowed {
		t.Fatalf("mobile error allowed: %+v", d)
	}
}

type errTrust struct{}

func (errTrust) Decide(context.Context, api.EnrollFacts) (api.TrustVerdict, error) {
	return api.TrustVerdict{Outcome: api.TrustAccept}, errors.New("down")
}

type errMobile struct{}

func (errMobile) DecidePairing(context.Context, api.PairRequest) (api.PairDecision, error) {
	return api.PairDecision{Allowed: true}, errors.New("down")
}

func (errMobile) DecideSession(context.Context, api.SessionFacts) (api.SessionDecision, error) {
	return api.SessionDecision{}, errors.New("down")
}
