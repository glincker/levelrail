package api

import (
	"strings"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/envsensitive"
	"github.com/glincker/levelrail/internal/fixit"
)

// repairProposals turns diagnosed causes into proposals, ending with a plain
// redeploy. clean masks secrets in free text; no secret-looking value is kept.
func repairProposals(causes []diagnose.Cause, clean func(string) string) []fixit.RepairProposal {
	// ref: aa024726a908
	if clean == nil {
		clean = func(s string) string { return s }
	}
	var out []fixit.RepairProposal
	for _, c := range causes {
		for _, f := range c.Fixes {
			p := fixit.RepairProposal{
				Code: c.Code, Title: clean(c.Title), Label: clean(f.Label), Hint: clean(f.Hint),
				Explanation: clean(c.Explanation), Confidence: c.Confidence, Changes: []fixit.RepairChange{},
			}
			env, config, other := false, false, false
			for _, ch := range f.Changes {
				switch {
				case strings.HasPrefix(ch.Field, fixit.FieldEnvPrefix):
					env = true
				case ch.Field == fixit.FieldPort || ch.Field == fixit.FieldMemory || ch.Field == fixit.FieldHealthPath:
					config = true
				default:
					other = true
				}
				p.Changes = append(p.Changes, redactChange(ch, clean))
			}
			p.Appliable = f.Kind != diagnose.FixManual && !other && (env || config)
			switch {
			case !p.Appliable:
				p.Kind = fixit.ProposalManual
			case config:
				p.Kind = fixit.ProposalConfig
			default:
				p.Kind = fixit.ProposalEnv
			}
			out = append(out, p)
		}
	}
	out = append(out, fixit.RedeployProposal())
	return out
}

func redactChange(ch diagnose.Change, clean func(string) string) fixit.RepairChange {
	out := fixit.RepairChange{Field: ch.Field, From: ch.From, To: ch.To, NeedsInput: ch.NeedsInput}
	key, isEnv := strings.CutPrefix(ch.Field, fixit.FieldEnvPrefix)
	if !isEnv {
		out.From, out.To = clean(out.From), clean(out.To)
		return out
	}
	if out.From != "" && (envsensitive.Name(key) || envsensitive.Value(key, out.From) || clean(out.From) != out.From) {
		out.From, out.FromHidden = "", true
	}
	if out.To != "" && (envsensitive.Name(key) || envsensitive.Value(key, out.To) || clean(out.To) != out.To) {
		out.To, out.NeedsInput = "", true
	}
	return out
}
