package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/fixit"
)

func TestRepairProposalsKeepNoSecretValues(t *testing.T) {
	const secret = "s3cr3t-value-123"
	causes := []diagnose.Cause{{
		Code: "X", Title: "t", Explanation: "log said " + secret,
		Fixes: []diagnose.Fix{
			{Label: "set it", Kind: diagnose.FixPatch, Changes: []diagnose.Change{{Field: "env.API_TOKEN", From: secret, To: secret}}},
			{Label: "path", Kind: diagnose.FixPatch, Changes: []diagnose.Change{{Field: "git_source.build_path", To: "Dockerfile"}}},
		},
	}}
	got := repairProposals(causes, func(s string) string { return strings.ReplaceAll(s, secret, "***") })
	if len(got) != 3 {
		t.Fatalf("proposals = %d", len(got))
	}
	ch := got[0].Changes[0]
	if ch.From != "" || ch.To != "" || !ch.NeedsInput || !ch.FromHidden || strings.Contains(got[0].Explanation, secret) {
		t.Fatalf("secret kept: %+v", got[0])
	}
	if got[1].Appliable || got[1].Kind != fixit.ProposalManual {
		t.Fatalf("unsupported field must be advice only: %+v", got[1])
	}
}
