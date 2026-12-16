package pipeline

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// scopedStepKinds are the step kinds that need no app to act on or read from.
var scopedStepKinds = []string{KindRun, KindTest, KindApproval, KindArtifactUpload, KindArtifactDownload}

// ScopedIssues lists what a project or instance pipeline may not do, since it
// has no app to build or deploy. Only a project has env to read. Anything else fails closed.
func ScopedIssues(def *Definition, scope string) []Issue {
	project := scope == store.PipelineScopeProject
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
			// Conditions are evaluated without project env, so a reference would silently be empty.
			if project && strings.Contains(s.If, "vars.") {
				add(fmt.Sprintf("job %q: if conditions cannot read vars", name))
			}
		}
		if project && strings.Contains(job.If, "vars.") {
			add(fmt.Sprintf("job %q: if conditions cannot read vars", name))
		}
	}
	if secrets, vars := ProjectEnvRefs(def); !project && (secrets || vars) {
		add("instance pipelines have no secrets or vars, use a project or app pipeline")
	}
	slices.SortFunc(out, func(a, b Issue) int { return strings.Compare(a.Message, b.Message) })
	return out
}

// ProjectEnvRefs reports whether def reads secrets or vars.
func ProjectEnvRefs(def *Definition) (secrets, vars bool) {
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			secrets = secrets || len(s.Secrets) > 0
		}
	}
	raw, err := json.Marshal(def)
	if err != nil {
		return true, true
	}
	return secrets || secretRefRe.Match(raw), len(varRefs(string(raw))) > 0
}

// varRefs lists the names read as ${{ vars.NAME }} in texts.
func varRefs(texts ...string) []string {
	var out []string
	for _, t := range texts {
		for _, m := range exprRe.FindAllStringSubmatch(t, -1) {
			if v := varRefRe.FindStringSubmatch(strings.TrimSpace(m[1])); v != nil {
				out = append(out, v[1])
			}
		}
	}
	return out
}
