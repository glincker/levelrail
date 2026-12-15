package runtimesettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// KeyImagesProtectedTags holds the protected tag rules as a JSON list of scope and pattern.
const KeyImagesProtectedTags = "images.protected_tags"

// protectedTagRulesMax mirrors imagelife.TagRulesMax; importing imagelife here would put it under every settings dependent.
const protectedTagRulesMax = 500

func init() {
	// ref: a5206ce6b861
	Register(Definition{
		Key: KeyImagesProtectedTags, Category: CategoryDeploys, Kind: KindString, Default: "",
		Apply:       ApplyLive,
		CheckValue:  checkProtectedTagRules,
		Title:       "Protected image tags",
		Description: "Tag patterns that image retention and prune never remove, as a JSON list of scope and pattern. Set them with the images protect CLI or the protected-tags API rather than by hand.",
	})
}

// checkProtectedTagRules applies the same rules as imagelife.ParseTagRules, kept stdlib only for fan-in.
func checkProtectedTagRules(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var rules []struct {
		Scope   string `json:"scope"`
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return fmt.Errorf("must be a JSON list of scope and pattern: %w", err)
	}
	if len(rules) > protectedTagRulesMax {
		return fmt.Errorf("at most %d rules", protectedTagRulesMax)
	}
	for _, r := range rules {
		if strings.TrimSpace(r.Pattern) == "" || strings.ContainsAny(r.Pattern, " \t/") {
			return fmt.Errorf("rule %q: pattern must be a tag glob without spaces or slashes", r.Pattern)
		}
		if _, err := path.Match(r.Pattern, ""); err != nil {
			return fmt.Errorf("rule %q: %w", r.Pattern, err)
		}
		if r.Scope == "global" {
			continue
		}
		kind, val, ok := strings.Cut(r.Scope, ":")
		if !ok || val == "" || (kind != "app" && kind != "repo") {
			return errors.New("scope must be global, app:<name> or repo:<repository>")
		}
		if _, err := path.Match(val, ""); kind == "repo" && err != nil {
			return fmt.Errorf("scope %q: %w", r.Scope, err)
		}
	}
	return nil
}
