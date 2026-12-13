package gitwriteback

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
)

// Finding is a suspected credential in a file the commit would write. The
// value itself is never carried, only its rule and fingerprint.
type Finding struct {
	RuleID      string `json:"rule_id"`
	Path        string `json:"path"`
	Line        int    `json:"line"`
	Fingerprint string `json:"fingerprint"`
}

// ScanChanges checks every added or changed file body for credentials.
func ScanChanges(changes []Change, lim secretscan.Limits) []Finding {
	// ref: 83b41def50b0
	var out []Finding
	for _, c := range changes {
		if c.Delete {
			continue
		}
		for _, f := range secretscan.ScanText(c.Path, []byte(c.Content), lim).Findings {
			out = append(out, Finding{RuleID: f.RuleID, Path: f.Path, Line: f.Line, Fingerprint: f.Fingerprint})
		}
	}
	return out
}

// AuthorFor picks the commit identity: the entry for owner/repo in overrides
// (format owner/repo=Name <email>), else the default pair.
func AuthorFor(repo Repo, defName, defEmail string, overrides []string) Identity {
	want := strings.ToLower(repo.Owner + "/" + repo.Name)
	for _, o := range overrides {
		key, val, ok := strings.Cut(o, "=")
		if !ok || strings.ToLower(strings.TrimSpace(key)) != want {
			continue
		}
		if id, ok := parseIdentity(val); ok {
			return id
		}
	}
	return Identity{Name: defName, Email: defEmail}
}

func parseIdentity(s string) (Identity, bool) {
	s = strings.TrimSpace(s)
	open, end := strings.LastIndex(s, "<"), strings.LastIndex(s, ">")
	if open <= 0 || end < open {
		return Identity{}, false
	}
	name, email := strings.TrimSpace(s[:open]), strings.TrimSpace(s[open+1:end])
	if name == "" || email == "" {
		return Identity{}, false
	}
	return Identity{Name: name, Email: email}, true
}

// Outcome is the result of Write: either a commit or the reasons it was refused.
type Outcome struct {
	Result   CommitResult
	Refusals []Refusal
	Findings []Finding
}

// Write runs the decider and the secret scan, then commits. Nothing reaches
// the provider when either refuses.
func Write(ctx context.Context, p Provider, token string, req CommitRequest, lim Limits, scan secretscan.Limits) (Outcome, error) {
	def, err := p.DefaultBranch(ctx, token, req.Repo)
	if err != nil {
		return Outcome{}, err
	}
	if refusals := Check(req, def, lim); len(refusals) > 0 {
		return Outcome{Refusals: refusals}, nil
	}
	if findings := ScanChanges(req.Changes, scan); len(findings) > 0 {
		return Outcome{Findings: findings, Refusals: []Refusal{{Code: RefuseSecret, Detail: "the files look like they contain credentials: remove them or use a secret reference"}}}, nil
	}
	if req.Base == "" {
		req.Base = def
	}
	res, err := p.Commit(ctx, token, req)
	return Outcome{Result: res}, err
}
