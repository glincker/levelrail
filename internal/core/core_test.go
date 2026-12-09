package core_test

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/core/fakecore"
)

func TestCoreRegistryDefaultsAndFake(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	d := core.Get()
	if d.Source != api.SourceCommunity {
		t.Fatalf("source %q", d.Source)
	}
	req := api.PlaceRequest{NeedMB: 10, Candidates: []api.Candidate{{NodeID: "a", Local: true}, {NodeID: "b", FreeMB: 99}}}
	res, _ := d.Placement.Rank(ctx, req)
	if !res.Evaluations[0].Eligible || res.Evaluations[1].Eligible {
		t.Fatalf("community placement %+v", res)
	}
	if v, _ := d.Trust.Decide(ctx, api.EnrollFacts{Kind: "node"}); v.Outcome != api.TrustReject {
		t.Fatalf("node trust %+v", v)
	}
	if v, _ := d.Trust.Decide(ctx, api.EnrollFacts{Kind: "builder"}); v.Outcome != api.TrustAccept {
		t.Fatalf("builder trust %+v", v)
	}
	core.Set(api.Deciders{Placement: fakecore.New().Placement})
	d = core.Get()
	res, _ = d.Placement.Rank(ctx, req)
	if res.Evaluations[0].NodeID != "b" || !res.Evaluations[0].Eligible {
		t.Fatalf("fake placement %+v", res)
	}
	if d.Trust == nil || d.Source != api.SourceCommunity {
		t.Fatalf("fallback members %+v", d.Source)
	}
}
