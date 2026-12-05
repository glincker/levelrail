package pipeline

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// reservedServiceName would shadow the container's own loopback entry.
const reservedServiceName = "localhost"

func serviceIssues(root *yaml.Node, jp string, job *Job) []Issue {
	// ref: 9e4852511eb5
	if len(job.Services) == 0 {
		return nil
	}
	var issues []Issue
	add := func(path, msg string) {
		issues = append(issues, Issue{Path: path, Line: lineFor(root, strings.Split(path, ".")), Message: msg})
	}
	hasContainer := false
	for _, s := range job.AllSteps() {
		hasContainer = hasContainer || s.NeedsContainer()
	}
	if !hasContainer {
		add(jp+".services", "services need at least one step that runs in the job container")
	}
	if len(job.RunsOn) > 0 {
		add(jp+".services", "services run only on the control plane's own node and cannot be combined with runs_on")
	}
	seen := map[string]bool{}
	for i, s := range job.Services {
		sp := fmt.Sprintf("%s.services.%d", jp, i)
		if s.Name == reservedServiceName {
			add(sp+".name", fmt.Sprintf("service name %q is reserved", s.Name))
		}
		if seen[s.Name] {
			add(sp+".name", fmt.Sprintf("duplicate service %q", s.Name))
		}
		seen[s.Name] = true
		literal := append([]string{s.Image}, s.Command...)
		if s.Health != nil {
			literal = append(literal, s.Health.Command)
		}
		for _, v := range literal {
			if strings.Contains(v, "${{") {
				add(sp, "expressions are only allowed in a service's env")
				break
			}
		}
		for _, k := range sortedKeys(s.Env) {
			if !envKeyRe.MatchString(k) {
				add(sp+".env", fmt.Sprintf("invalid environment variable name %q", k))
			}
		}
	}
	return issues
}
