package pipeline

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// scopedStepKinds are the step kinds that need no app to act on or read from.
var scopedStepKinds = []string{KindRun, KindTest, KindApproval, KindArtifactUpload, KindArtifactDownload}

// ScopedIssues lists what a project or instance pipeline may not do, since it
// has no app to build, deploy or read secrets from. Anything else fails closed.
func ScopedIssues(def *Definition) []Issue {
	// ref: 1a15ac535034
	var out []Issue
	add := func(msg string) { out = append(out, Issue{Message: msg, Severity: "error"}) }
	for name, job := range def.Jobs {
		if job.Environment != "" {
			add(fmt.Sprintf("job %q: environment needs an app pipeline", name))
		}
		if job.OIDC != nil {
			add(fmt.Sprintf("job %q: oidc needs an app pipeline", name))
		}
		for _, s := range job.AllSteps() {
			if s.Kind() == KindNotify {
				// Only the channel form works without an app; the run checks the channel's team.
				if s.With["channel"] == "" || s.With["app"] != "" {
					add(fmt.Sprintf("job %q: notify needs with.channel and no with.app in a project or instance pipeline", name))
				}
			} else if !slices.Contains(scopedStepKinds, s.Kind()) {
				add(fmt.Sprintf("job %q: step %q needs an app pipeline", name, s.Kind()))
			}
			if len(s.Secrets) > 0 {
				add(fmt.Sprintf("job %q: step secrets need an app pipeline", name))
			}
		}
	}
	if raw, err := json.Marshal(def); err != nil || secretRefRe.Match(raw) {
		add("secrets references need an app pipeline")
	}
	slices.SortFunc(out, func(a, b Issue) int { return strings.Compare(a.Message, b.Message) })
	return out
}
