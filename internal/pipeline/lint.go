package pipeline

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Issue severities. Validate only reports errors, Lint adds warnings.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Rule ids of the lint warnings. Errors carry the id of the field they came from.
const (
	RuleImageUnpinned = "image-unpinned"
	RuleLiteralSecret = "literal-secret"
	RuleNoEnvironment = "deploy-without-environment"
)

var secretEnvName = regexp.MustCompile(`(?i)(token|secret|passw(or)?d|api_?key|private_?key|access_?key|credential)`)

// Lint validates like Validate and also reports warnings for definitions that
// are valid but risky. The definition is non-nil when no issue is an error.
func Lint(data []byte) (*Definition, []Issue) {
	// ref: 45dc4220d215
	def, issues := Validate(data)
	if def == nil {
		return nil, issues
	}
	var root yaml.Node
	if yaml.NewDecoder(bytes.NewReader(data)).Decode(&root) != nil {
		return def, issues
	}
	return def, append(issues, warnings(def, &root)...)
}

// HasErrors reports whether any issue is an error.
func HasErrors(issues []Issue) bool {
	for _, i := range issues {
		if i.Severity != SeverityWarning {
			return true
		}
	}
	return false
}

// ruleFor names the rule behind an error by its field, with job names,
// input names and list positions replaced by *.
func ruleFor(path string) string {
	if path == "" {
		return "pipeline"
	}
	parts := strings.Split(path, ".")
	for i, p := range parts {
		if _, err := strconv.Atoi(p); err == nil || (i > 0 && (parts[i-1] == "jobs" || parts[i-1] == "inputs")) {
			parts[i] = "*"
		}
	}
	return strings.Join(parts, ".")
}

func warnings(def *Definition, root *yaml.Node) []Issue {
	var out []Issue
	add := func(path, rule, msg string) {
		out = append(out, Issue{Path: path, Line: lineFor(root, strings.Split(path, ".")), Message: msg, Severity: SeverityWarning, Rule: rule})
	}
	names := make([]string, 0, len(def.Jobs))
	for n := range def.Jobs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		j := def.Jobs[n]
		jp := "jobs." + n
		if unpinnedImage(j.Image) {
			add(jp+".image", RuleImageUnpinned, fmt.Sprintf("image %q has no tag or uses latest, pin a version or digest", j.Image))
		}
		if j.Environment == "" && deploysApp(j) {
			add(jp, RuleNoEnvironment, "job deploys but names no environment, set environment so a protected one asks for approval")
		}
		for i, s := range j.Services {
			if unpinnedImage(s.Image) {
				add(fmt.Sprintf("%s.services.%d.image", jp, i), RuleImageUnpinned, fmt.Sprintf("image %q has no tag or uses latest, pin a version or digest", s.Image))
			}
		}
		for i, s := range j.Steps {
			for _, k := range sortedKeys(s.Env) {
				if literalSecret(k, s.Env[k]) {
					add(fmt.Sprintf("%s.steps.%d.env.%s", jp, i, k), RuleLiteralSecret, k+" looks like a credential set to a literal value, use a secret")
				}
			}
		}
		for _, k := range sortedKeys(j.Env) {
			if literalSecret(k, j.Env[k]) {
				add(jp+".env."+k, RuleLiteralSecret, k+" looks like a credential set to a literal value, use a secret")
			}
		}
	}
	return out
}

func literalSecret(name, value string) bool {
	return value != "" && !strings.Contains(value, "${{") && secretEnvName.MatchString(name)
}

// unpinnedImage is true for an image with no tag or the latest tag.
func unpinnedImage(image string) bool {
	if image == "" || strings.Contains(image, "${{") || strings.Contains(image, "@sha256:") {
		return false
	}
	last := image[strings.LastIndex(image, "/")+1:]
	tag, found := strings.CutPrefix(last[strings.Index(last+":", ":"):], ":")
	return !found || tag == "" || tag == "latest"
}

// deploysApp is true for a job with a deploy or promote step.
func deploysApp(j *Job) bool {
	for _, s := range j.Steps {
		if k := s.Kind(); k == KindDeploy || k == KindPromote {
			return true
		}
	}
	return false
}
