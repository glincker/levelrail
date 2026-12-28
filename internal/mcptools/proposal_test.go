package mcptools

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/diagnose"
)

func diagnosis(confidence string, fixes ...apiclient.DiagnosisFix) apiclient.DiagnosisResource {
	return apiclient.DiagnosisResource{Causes: []apiclient.DiagnosisCause{{Code: "WRONG_PORT", Confidence: confidence, Fixes: fixes}}}
}

func patch(field, from, to string) apiclient.DiagnosisFix {
	return apiclient.DiagnosisFix{N: 1, Kind: "patch", Changes: []apiclient.DiagnosisChange{{Field: field, From: from, To: to}}}
}

func TestBuildProposalProposesOneUndoableFix(t *testing.T) {
	got := buildProposal(diagnosis("high", patch("port", "3000", "8080")))
	if got.Action == nil || got.NoProposal != "" || got.Action.Undo[0].To != "3000" || got.Action.Undo[0].From != "8080" {
		t.Fatalf("got %+v", got)
	}
}

func TestBuildProposalRefusesAnythingUnsafe(t *testing.T) {
	cases := map[string]apiclient.DiagnosisResource{
		"no cause":        {},
		"low confidence":  diagnosis("medium", patch("port", "3000", "8080")),
		"two candidates":  diagnosis("high", patch("port", "1", "2"), patch("port", "1", "3")),
		"env var":         diagnosis("high", patch("env.ALLOWED_HOSTS", "a", "evil.example")),
		"not a port":      diagnosis("high", patch("port", "3000", "80; rm -rf /")),
		"path escape":     diagnosis("high", patch("git_source.build_path", "app", "../../etc")),
		"nothing to undo": diagnosis("high", patch("port", "", "8080")),
		"manual only":     diagnosis("high", apiclient.DiagnosisFix{Kind: "manual"}),
	}
	for name, d := range cases {
		if got := buildProposal(d); got.Action != nil || got.NoProposal == "" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestProposalValuesMatchDiagnose(t *testing.T) {
	if fixBuildPathField != diagnose.GitSourceBuildPathField || fixConfidenceHigh != diagnose.ConfidenceHigh || fixKindPatch != diagnose.FixPatch {
		t.Fatal("proposal constants drifted from diagnose")
	}
}
