package mcptools

import (
	"path"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Copies of the diagnose values, so this package does not link the rules; a test pins them.
const (
	fixBuildPathField = "git_source.build_path"
	fixConfidenceHigh = "high"
	fixKindPatch      = "patch"
)

// Proposal is read only: applying it stays a separate call through the normal gates.
type Proposal struct {
	Cause  string  `json:"cause,omitempty"`
	Action *Action `json:"action,omitempty"`
	// NoProposal says why there is no safe action.
	NoProposal string `json:"no_safe_proposal,omitempty"`
}

// Action is one fix from the diagnosis and the values that put it back.
type Action struct {
	Fix      int                         `json:"fix"`
	Label    string                      `json:"label"`
	Changes  []apiclient.DiagnosisChange `json:"changes"`
	Undo     []apiclient.DiagnosisChange `json:"undo"`
	Redeploy bool                        `json:"redeploy,omitempty"`
}

// safeFields pairs each field a proposal may set with the check its value must pass.
// Env vars and commands are left out: their values can come from log text.
var safeFields = map[string]func(string) bool{
	"port":                  validPort,
	fixBuildPathField:       validBuildPath,
	"health.readiness.path": validURLPath,
}

// buildProposal reads the top cause only. Choosing between several repairs is left to the reader.
func buildProposal(d apiclient.DiagnosisResource) Proposal {
	// ref: d22703c11603
	if len(d.Causes) == 0 {
		return Proposal{NoProposal: "no typed cause was found"}
	}
	c := d.Causes[0]
	out := Proposal{Cause: c.Code}
	if c.Confidence != fixConfidenceHigh {
		out.NoProposal = "the cause is not certain enough"
		return out
	}
	var patches []apiclient.DiagnosisFix
	for _, f := range c.Fixes {
		if f.Kind == fixKindPatch {
			patches = append(patches, f)
		}
	}
	switch {
	case len(patches) == 0:
		out.NoProposal = "the fix needs a value or a step from a person"
	case len(patches) > 1:
		out.NoProposal = "there is more than one possible fix"
	default:
		out.Action, out.NoProposal = action(patches[0])
	}
	return out
}

func action(f apiclient.DiagnosisFix) (*Action, string) {
	if len(f.Changes) == 0 {
		return nil, "the fix changes nothing"
	}
	a := &Action{Fix: f.N, Label: f.Label, Changes: f.Changes, Redeploy: f.Redeploy}
	for _, ch := range f.Changes {
		valid, ok := safeFields[ch.Field]
		if !ok || ch.NeedsInput || !valid(ch.To) {
			return nil, "the fix sets a field or value that is not safe to propose"
		}
		if ch.From == "" {
			return nil, "the current value is unknown, so the fix could not be undone"
		}
		a.Undo = append(a.Undo, apiclient.DiagnosisChange{Field: ch.Field, From: ch.To, To: ch.From})
	}
	return a, ""
}

func validPort(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n > 0 && n <= 65535
}

func plainPath(v string) bool {
	return v != "" && !strings.ContainsFunc(v, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-", r))
	}) && !strings.Contains(v, "..")
}

func validBuildPath(v string) bool { return plainPath(v) && !path.IsAbs(v) }

func validURLPath(v string) bool { return plainPath(v) && path.IsAbs(v) }
