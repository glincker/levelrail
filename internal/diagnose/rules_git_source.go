package diagnose

import (
	"regexp"
	"strings"
)

// CauseGitSourceFailed is a deploy that could not fetch its source from git.
const CauseGitSourceFailed = "GIT_SOURCE_FAILED"

// Only control plane fetch wrappers, so image pulls and build steps never match.
var gitSourceScope = []string{"sourcecache:", "webhook: fetch", "fetch source", "build: detect: clone", "commit not found: "}

var gitHostRe = regexp.MustCompile(`(?:sourcecache: fetch |https?://(?:[^/@\s"]*@)?)([A-Za-z0-9.-]+(?::\d+)?)`)

var gitSourceReasons = []struct {
	needles []string
	title   string
	expl    string
	hint    string
}{
	{[]string{"commit not found", "couldn't find remote ref", "reference not found"}, "Branch or commit not found", "The repository no longer has the branch or commit this deploy asked for.", "Check that the branch still exists and set the app's git source to one that does."},
	{[]string{"authentication required", "authorization failed"}, "Git host refused the login", "The git host rejected the fetch, so the token or deploy key is missing, wrong or expired.", "Reconnect the app's git source or replace its token."},
	{[]string{"repository not found"}, "Repository not found", "The git host has no repository at this address, or the login cannot see it.", "Check the repository URL and that the token has access to it."},
}

func gitSourceLine(text string) bool {
	// ref: b634826d1add
	low := strings.ToLower(text)
	for _, s := range gitSourceScope {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

func ruleGitSource(_ Input, lines []line) *Cause {
	for _, l := range lines {
		if !gitSourceLine(l.text) {
			continue
		}
		low := strings.ToLower(l.text)
		for _, r := range gitSourceReasons {
			for _, n := range r.needles {
				if !strings.Contains(low, n) {
					continue
				}
				// Rebuilt from the host: the raw line can carry URL credentials.
				excerpt := "Source fetch failed: " + n
				if m := gitHostRe.FindStringSubmatch(l.text); m != nil {
					excerpt += " (" + m[1] + ")"
				}
				return &Cause{
					Code:        CauseGitSourceFailed,
					Title:       r.title,
					Explanation: r.expl,
					Confidence:  ConfidenceHigh,
					Evidence:    []Signal{{Source: l.source, Excerpt: excerpt}},
					Fixes:       []Fix{{Label: "Fix the git source", Kind: FixManual, Hint: r.hint, Redeploy: true}},
				}
			}
		}
	}
	return nil
}
