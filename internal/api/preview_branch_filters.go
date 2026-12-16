package api

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	maxPreviewFilterEntries = 20
	maxPreviewFilterLen     = 200
)

func matchAnyGlob(globs []string, name string) bool {
	// ref: 5f8016e9ad50
	for _, g := range globs {
		if ok, _ := path.Match(g, name); ok {
			return true
		}
	}
	return false
}

// previewBranchFilterMessage returns why the pull request's branches are filtered out, or "" to go ahead.
// Empty target globs mean the app's tracked branch, as before filters existed.
func previewBranchFilterMessage(s store.PreviewAppSettings, tracked string, ev webhook.PullRequestEvent) string {
	if ev.BaseRef != "" {
		if len(s.TargetBranches) == 0 {
			if ev.BaseRef != tracked {
				return fmt.Sprintf("ignored: pull request #%d targets %q, previews trigger on %q only\n", ev.Number, ev.BaseRef, tracked)
			}
		} else if !matchAnyGlob(s.TargetBranches, ev.BaseRef) {
			return fmt.Sprintf("ignored: pull request #%d targets %q, which matches none of the target branch filters\n", ev.Number, ev.BaseRef)
		}
	}
	if matchAnyGlob(s.HeadExclude, ev.HeadRef) {
		return fmt.Sprintf("ignored: pull request #%d head branch %q is excluded by a head branch filter\n", ev.Number, ev.HeadRef)
	}
	if len(s.HeadInclude) > 0 && !matchAnyGlob(s.HeadInclude, ev.HeadRef) {
		return fmt.Sprintf("ignored: pull request #%d head branch %q matches none of the head branch include filters\n", ev.Number, ev.HeadRef)
	}
	return ""
}

// cleanPreviewGlobs trims, drops blanks and validates each glob; the bad pattern goes in the error text.
func cleanPreviewGlobs(field string, in []string) ([]string, string) {
	out := []string{}
	for _, g := range in {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if len(g) > maxPreviewFilterLen || strings.IndexFunc(g, unicode.IsControl) >= 0 {
			return nil, fmt.Sprintf("%s: invalid pattern %q", field, g)
		}
		if _, err := path.Match(g, ""); err != nil {
			return nil, fmt.Sprintf("%s: invalid pattern %q", field, g)
		}
		out = append(out, g)
	}
	if len(out) > maxPreviewFilterEntries {
		return nil, fmt.Sprintf("%s must have at most %d entries", field, maxPreviewFilterEntries)
	}
	return out, ""
}

// applyPreviewTriggerFields validates the branch globs and the label list of a policy update.
func applyPreviewTriggerFields(s *store.PreviewAppSettings, req setPreviewPolicyRequest) string {
	for _, f := range []struct {
		name string
		in   *[]string
		dst  *[]string
	}{
		{"target_branches", req.TargetBranches, &s.TargetBranches},
		{"head_include", req.HeadInclude, &s.HeadInclude},
		{"head_exclude", req.HeadExclude, &s.HeadExclude},
	} {
		if f.in == nil {
			continue
		}
		clean, msg := cleanPreviewGlobs(f.name, *f.in)
		if msg != "" {
			return msg
		}
		*f.dst = clean
	}
	if req.RequireLabels == nil {
		return ""
	}
	labels := []string{}
	for _, l := range *req.RequireLabels {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if len(l) > maxPreviewLabelLen || strings.IndexFunc(l, unicode.IsControl) >= 0 {
			return fmt.Sprintf("require_labels: invalid label %q", l)
		}
		labels = append(labels, l)
	}
	if len(labels) > maxPreviewFilterEntries {
		return fmt.Sprintf("require_labels must have at most %d entries", maxPreviewFilterEntries)
	}
	s.RequireLabels = labels
	return ""
}
