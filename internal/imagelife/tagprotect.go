package imagelife

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// TagProtectPrefix starts the protect reason of an image kept by a tag rule.
const TagProtectPrefix = "protected by "

// ScopeGlobal applies a rule to every image; "app:<name>" and "repo:<glob>" narrow it.
const ScopeGlobal = "global"

// TagRulesMax bounds the saved list so one write cannot bloat the settings row.
const TagRulesMax = 500

// TagRule exempts images whose tag matches Pattern (a glob) from retention and prune.
type TagRule struct {
	Scope   string `json:"scope"`
	Pattern string `json:"pattern"`
}

// CheckTagRule validates one rule.
func CheckTagRule(r TagRule) error {
	// ref: 037d0c75cda1
	if strings.TrimSpace(r.Pattern) == "" || strings.ContainsAny(r.Pattern, " \t/") {
		return errors.New("pattern must be a tag glob without spaces or slashes")
	}
	if _, err := path.Match(r.Pattern, ""); err != nil {
		return fmt.Errorf("pattern: %w", err)
	}
	if r.Scope == ScopeGlobal {
		return nil
	}
	kind, val, ok := strings.Cut(r.Scope, ":")
	if !ok || val == "" || (kind != "app" && kind != "repo") {
		return errors.New("scope must be global, app:<name> or repo:<repository>")
	}
	if kind == "repo" {
		if _, err := path.Match(val, ""); err != nil {
			return fmt.Errorf("scope: %w", err)
		}
	}
	return nil
}

// ParseTagRules reads the saved list; an empty value is no rules.
func ParseTagRules(raw string) ([]TagRule, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []TagRule
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("must be a JSON list of scope and pattern: %w", err)
	}
	if len(out) > TagRulesMax {
		return nil, fmt.Errorf("at most %d rules", TagRulesMax)
	}
	for _, r := range out {
		if err := CheckTagRule(r); err != nil {
			return nil, fmt.Errorf("rule %q %q: %w", r.Scope, r.Pattern, err)
		}
	}
	return out, nil
}

// SplitTagRef splits "host/repo:tag" into repository and tag; a digest ref has no tag.
func SplitTagRef(ref string) (repo, tag string) {
	if strings.Contains(ref, "@") {
		return ref, ""
	}
	i := strings.LastIndex(ref, ":")
	if i < 0 || strings.Contains(ref[i:], "/") {
		return ref, "latest"
	}
	return ref[:i], ref[i+1:]
}

// MatchTagRule returns the first rule protecting repo:tag for an image owned by apps.
func MatchTagRule(rules []TagRule, repo, tag string, apps map[string]bool) (TagRule, bool) {
	if tag == "" {
		return TagRule{}, false
	}
	for _, r := range rules {
		if ok, _ := path.Match(r.Pattern, tag); !ok {
			continue
		}
		kind, val, _ := strings.Cut(r.Scope, ":")
		switch {
		case r.Scope == ScopeGlobal:
			return r, true
		case kind == "app" && apps[val]:
			return r, true
		case kind == "repo":
			if m, _ := path.Match(val, repo); m || val == repo {
				return r, true
			}
		}
	}
	return TagRule{}, false
}

// ApplyTagRules marks every image with a protected tag as kept, naming the pattern.
func ApplyTagRules(entries []Entry, rules []TagRule) {
	if len(rules) == 0 {
		return
	}
	for i := range entries {
		e := &entries[i]
		owners := map[string]bool{}
		for _, u := range e.Apps {
			owners[u.App] = true
		}
		for _, ref := range e.Tags {
			repo, tag := SplitTagRef(ref)
			if r, ok := MatchTagRule(rules, repo, tag, owners); ok {
				e.Protected, e.ProtectReason = true, TagProtectPrefix+r.Pattern
				break
			}
		}
	}
}
