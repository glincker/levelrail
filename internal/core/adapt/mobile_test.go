package adapt_test

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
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

func TestDiagnoseInputMasksLogTail(t *testing.T) {
	in := diagnose.Input{RecentLogLines: []string{"GET /x?token=abc123 failed"}, Attempt: &diagnose.AttemptInput{Error: "Bearer abcdef"}}
	out := adapt.DiagnoseInput(in)
	if strings.Contains(out.LogTail[0], "abc123") || strings.Contains(out.Attempt.Error, "abcdef") {
		t.Fatalf("unmasked: %+v", out)
	}
}
