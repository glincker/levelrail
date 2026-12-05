package pipeline

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// LocalPlan is the part of a definition that runs on a developer's machine.
type LocalPlan struct {
	Def *Definition
	// YAML is the definition snapshot reduced to the selected jobs.
	YAML string
	// Jobs lists the selected jobs so that each follows everything it needs.
	Jobs []string
	// Needs holds each selected job's explicit and stage-implied needs.
	Needs map[string][]string
	// Secrets lists every secret name the selected jobs reference.
	Secrets []string
	// Unsupported lists what the selected jobs use that cannot run locally.
	Unsupported []Issue
}

var localStepKinds = []string{KindRun, KindTest, KindArtifactUpload, KindArtifactDownload}

// PlanLocal validates data like the server does and selects job (all jobs
// when empty) together with everything it needs.
func PlanLocal(data []byte, job string) (*LocalPlan, []Issue) {
	// ref: 72a3b7164535
	def, issues := Validate(data)
	if len(issues) > 0 {
		return nil, issues
	}
	selected := map[string]bool{}
	var order []string
	needs := map[string][]string{}
	var visit func(name string)
	visit = func(name string) {
		if selected[name] {
			return
		}
		selected[name] = true
		needs[name] = implicitNeeds(def, name, def.Jobs[name])
		for _, n := range needs[name] {
			visit(n)
		}
		order = append(order, name)
	}
	names := def.JobOrder
	if len(names) != len(def.Jobs) {
		names = sortedJobNames(def)
	}
	if job != "" {
		if def.Jobs[job] == nil {
			return nil, []Issue{{Path: "jobs", Message: fmt.Sprintf("no job %q (jobs: %s)", job, strings.Join(names, ", "))}}
		}
		names = []string{job}
	}
	for _, n := range names {
		visit(n)
	}
	snapshot, err := keepJobs(data, selected)
	if err != nil {
		return nil, []Issue{{Message: err.Error()}}
	}
	p := &LocalPlan{Def: def, YAML: snapshot, Jobs: order, Needs: needs}
	secrets := map[string]bool{}
	for _, name := range order {
		jd := def.Jobs[name]
		p.Unsupported = append(p.Unsupported, localUnsupported(name, jd)...)
		localSecrets(def, jd, secrets)
	}
	for n := range secrets {
		p.Secrets = append(p.Secrets, n)
	}
	sort.Strings(p.Secrets)
	return p, nil
}

func localUnsupported(name string, jd *Job) []Issue {
	var out []Issue
	add := func(path, msg string) { out = append(out, Issue{Path: "jobs." + name + path, Message: msg}) }
	if jd.Node != "" {
		add(".node", "node placement needs a control plane")
	}
	if len(jd.RunsOn) > 0 {
		add(".runs_on", "node labels need a control plane")
	}
	if jd.OIDC != nil {
		add(".oidc", "oidc tokens are minted only by a control plane")
	}
	if len(jd.Cache) > 0 {
		add(".cache", "job cache volumes are not supported locally")
	}
	if len(jd.Reports) > 0 {
		add(".reports", "test report collection is not supported locally")
	}
	check := func(block string, steps []Step) {
		for i, s := range steps {
			at := fmt.Sprintf(".%s.%d", block, i)
			if !slices.Contains(localStepKinds, s.Kind()) {
				add(at+".uses", fmt.Sprintf("step kind %q needs a control plane", s.Kind()))
			}
			if s.Cache != nil {
				add(at+".cache", "the step cache is not supported locally")
			}
			if s.Kind() != KindTest {
				continue
			}
			for k := range s.With {
				if k != "command" {
					add(at+".with."+k, fmt.Sprintf("test step option %q is not supported locally", k))
				}
			}
		}
	}
	check("steps", jd.Steps)
	check("finally", jd.Finally)
	return out
}

func localSecrets(def *Definition, jd *Job, into map[string]bool) {
	texts := append(mapText(def.Env), mapText(jd.Env)...)
	for _, s := range jd.AllSteps() {
		for _, n := range s.Secrets {
			into[n] = true
		}
		texts = append(texts, s.Run, s.If)
		texts = append(texts, mapText(s.Env)...)
		texts = append(texts, mapText(s.With)...)
	}
	for _, svc := range jd.Services {
		texts = append(texts, mapText(svc.Env)...)
	}
	for _, t := range texts {
		for _, m := range secretRefRe.FindAllStringSubmatch(t, -1) {
			into[m[1]] = true
		}
	}
}

// keepJobs rewrites the YAML so the jobs mapping holds only the kept jobs.
func keepJobs(data []byte, keep map[string]bool) (string, error) {
	var root yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&root); err != nil {
		return "", fmt.Errorf("read definition: %w", err)
	}
	if len(root.Content) == 0 {
		return "", fmt.Errorf("empty definition")
	}
	jobs := mapValue(root.Content[0], "jobs")
	if jobs == nil {
		return "", fmt.Errorf("no jobs defined")
	}
	var kept []*yaml.Node
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		if keep[jobs.Content[i].Value] {
			kept = append(kept, jobs.Content[i], jobs.Content[i+1])
		}
	}
	// A dropped job may own an anchor that a kept one aliases.
	if len(kept) == len(jobs.Content) {
		return string(data), nil
	}
	jobs.Content = kept
	out, err := yaml.Marshal(&root)
	if err != nil {
		return "", fmt.Errorf("rewrite definition: %w", err)
	}
	if _, err := Parse(out); err != nil {
		return "", fmt.Errorf("cannot run this job on its own (%w); run the whole file", err)
	}
	return string(out), nil
}
