package adapt_test

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
)

func TestApplyPairDecisionDeniesWidening(t *testing.T) {
	held := []string{"read"}
	for _, d := range []api.PairDecision{{}, {Allowed: true}, {Allowed: true, Abilities: []string{"read", "deploy"}}} {
		if _, _, ok := adapt.ApplyPairDecision(held, time.Hour, d); ok {
			t.Fatalf("decision %+v must be refused", d)
		}
	}
	ab, ttl, ok := adapt.ApplyPairDecision(held, time.Hour, api.PairDecision{Allowed: true, Abilities: []string{"read"}, TTLSecs: 7200})
	if !ok || len(ab) != 1 || ttl != time.Hour {
		t.Fatalf("ttl must not grow: %v %v %v", ab, ttl, ok)
	}
}
