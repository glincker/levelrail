package pipeline

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// Issue is one validation problem, located by dotted path and source line.
type Issue struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Message string `json:"message"`
	// Severity is error or warning. Rule names the check, empty only on a hand built Issue.
	Severity string `json:"severity,omitempty"`
	Rule     string `json:"rule,omitempty"`
}

func (i Issue) String() string {
	if i.Line > 0 {
		return fmt.Sprintf("line %d: %s (%s)", i.Line, i.Message, i.Path)
	}
	return fmt.Sprintf("%s (%s)", i.Message, i.Path)
}

var yamlLineRe = regexp.MustCompile(`line (\d+)`)

// Validate parses data, checks it against the JSON Schema, then runs the
// semantic checks (needs graph, conditions, step arguments, cron
// expressions). The definition is non-nil only when there are no issues.
func Validate(data []byte) (*Definition, []Issue) {
	def, issues := validate(data)
	for i := range issues {
		issues[i].Severity = SeverityError
		issues[i].Rule = ruleFor(issues[i].Path)
	}
	return def, issues
}

func validate(data []byte) (*Definition, []Issue) {
	var root yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&root); err != nil {
		line := 0
		if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		return nil, []Issue{{Line: line, Message: "invalid yaml: " + strings.TrimPrefix(err.Error(), "yaml: ")}}
	}
	if line := lineFor(&root, []string{"include"}); hasTopKey(&root, "include") {
		return nil, []Issue{{Path: "include", Line: line, Message: "include reads files next to this one, so it works only in a file synced from a repository or saved with the CLI"}}
	}
	issues, err := schemaIssues(&root)
	if err != nil {
		return nil, []Issue{{Message: err.Error()}}
	}
	if len(issues) > 0 {
		return nil, issues
	}
	def, err := Parse(data)
	if err != nil {
		return nil, []Issue{{Message: strings.TrimPrefix(err.Error(), "pipeline: ")}}
	}
	issues = semanticIssues(def, &root)
	if len(issues) > 0 {
		return nil, issues
	}
	return def, nil
}

func hasTopKey(doc *yaml.Node, key string) bool {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(doc.Content[0].Content); i += 2 {
		if doc.Content[0].Content[i].Value == key {
			return true
		}
	}
	return false
}

func semanticIssues(def *Definition, root *yaml.Node) []Issue {
	var issues []Issue
	add := func(path, msg string) {
		issues = append(issues, Issue{Path: path, Line: lineFor(root, strings.Split(path, ".")), Message: msg})
	}

	if def.On.IsEmpty() {
		def.On.Manual = &ManualTrigger{}
		def.On.API = true
	}
	for _, kind := range []string{TriggerPush, TriggerPullRequest} {
		if err := def.On.pathFilter(kind).Validate(); err != nil {
			add("on."+kind, err.Error())
		}
	}
	if pr := def.On.PullRequest; pr != nil {
		for i, ty := range pr.Types {
			if !slices.Contains(PRTypes, ty) {
				add(fmt.Sprintf("on.pull_request.types.%d", i), fmt.Sprintf("unknown pull request type %q (use %s)", ty, strings.Join(PRTypes, ", ")))
			}
		}
	}
	for i, s := range def.On.Schedule {
		if err := cronexpr.Validate(s, time.UTC, time.Now()); err != nil {
			add(fmt.Sprintf("on.schedule.%d", i), err.Error())
		}
	}
	if pt := def.On.Pipeline; pt != nil {
		if len(pt.Pipelines) == 0 {
			add("on.pipeline", "name at least one upstream pipeline in pipelines")
		}
		if slices.Contains(pt.Pipelines, def.Name) {
			add("on.pipeline.pipelines", fmt.Sprintf("pipeline %q cannot start itself", def.Name))
		}
		for _, st := range pt.Status {
			if st != store.PipelineStatusSucceeded && st != store.PipelineStatusFailed {
				add("on.pipeline.status", fmt.Sprintf("unknown status %q (use succeeded, failed)", st))
			}
		}
	}
	if at := def.On.Alert; at != nil {
		if len(at.Rules) == 0 {
			add("on.alert", "name at least one alert rule in rules")
		}
		for _, sv := range at.Severity {
			if !slices.Contains(alertSeverities, sv) {
				add("on.alert.severity", fmt.Sprintf("unknown severity %q (use %s)", sv, strings.Join(alertSeverities, ", ")))
			}
		}
	}
	if def.On.Alert != nil {
		for _, prm := range def.DeclaredParameters() {
			if prm.Required && prm.Default == "" {
				add("on.alert", fmt.Sprintf("parameter %q is required and has no default, so an alert cannot start this pipeline: add a default or drop required", prm.Name))
			}
		}
	}
	if def.On.CertRenewed != nil {
		for _, prm := range def.DeclaredParameters() {
			if prm.Required && prm.Default == "" {
				add("on.cert_renewed", fmt.Sprintf("parameter %q is required and has no default, so a renewal cannot start this pipeline: add a default or drop required", prm.Name))
			}
		}
	}
	seen := map[string]bool{}
	for i, prm := range def.Parameters {
		if seen[prm.Name] {
			add(fmt.Sprintf("parameters.%d.name", i), fmt.Sprintf("duplicate parameter %q", prm.Name))
		}
		seen[prm.Name] = true
		if msg := validateParameter(prm); msg != "" {
			add(fmt.Sprintf("parameters.%d", i), msg)
		}
	}
	if def.On.Manual != nil {
		for name, in := range def.On.Manual.Inputs {
			if seen[name] {
				add("on.manual.inputs."+name, fmt.Sprintf("parameter %q is declared twice", name))
			}
			if msg := validateParameter(Parameter{Name: name, Type: in.Type, Default: in.Default, Choices: in.ChoiceList()}); msg != "" {
				add("on.manual.inputs."+name, msg)
			}
		}
	}
	if def.Concurrency != nil {
		if _, err := Interpolate(def.Concurrency.Group, Scope{Vars: map[string]string{}}); err != nil {
			add("concurrency.group", err.Error())
		}
	}

	names := make([]string, 0, len(def.Jobs))
	for k := range def.Jobs {
		names = append(names, k)
	}
	sort.Strings(names)

	for _, key := range names {
		job := def.Jobs[key]
		jp := "jobs." + key
		if len(def.Stages) > 0 && job.Stage != "" && !slices.Contains(def.Stages, job.Stage) {
			add(jp+".stage", fmt.Sprintf("stage %q is not listed in stages", job.Stage))
		}
		for i, n := range job.Needs {
			if _, ok := def.Jobs[n]; !ok {
				add(fmt.Sprintf("%s.needs.%d", jp, i), fmt.Sprintf("needs unknown job %q", n))
			} else if n == key {
				add(fmt.Sprintf("%s.needs.%d", jp, i), "a job cannot need itself")
			}
		}
		if job.If != "" {
			if err := ValidateCondition(job.If); err != nil {
				add(jp+".if", err.Error())
			}
		}
		if _, err := job.Matrix.Expand(); err != nil {
			add(jp+".matrix", err.Error())
		}
		if job.Matrix != nil && (job.Matrix.MaxParallel < 0 || job.Matrix.MaxParallel > MaxMatrixCombinations) {
			add(jp+".matrix.max_parallel", fmt.Sprintf("must be between 0 and %d", MaxMatrixCombinations))
		}
		if msg := parallelProblem(job); msg != "" {
			add(jp+".parallel", msg)
		}
		if job.OIDC != nil {
			hasAudience := strings.TrimSpace(job.OIDC.Audience) != ""
			for _, a := range job.OIDC.Audiences {
				if strings.TrimSpace(a) != "" {
					hasAudience = true
				}
			}
			if !hasAudience {
				add(jp+".oidc.audience", "audience or audiences is required when oidc is set")
			}
		}
		if _, err := ParseRunsOn(job.RunsOn); err != nil {
			add(jp+".runs_on", err.Error())
		}
		issues = append(issues, stepIssues(root, jp, job)...)
		issues = append(issues, artifactIssues(root, jp, job)...)
		issues = append(issues, serviceIssues(root, jp, job)...)
	}

	if def.StrictStages() {
		stageGraphIssues(def, names, add)
	}
	if cyc := findCycle(def, names); cyc != "" {
		add("jobs", "dependency cycle: "+cyc)
	}
	issues = append(issues, alertRefIssues(root)...)
	return issues
}

func stepIssues(root *yaml.Node, jp string, job *Job) []Issue {
	var issues []Issue
	add := func(path, msg string) {
		issues = append(issues, Issue{Path: path, Line: lineFor(root, strings.Split(path, ".")), Message: msg})
	}
	ids := map[string]bool{}
	sawContainer := false
	needsContainer := false
	for i, s := range job.AllSteps() {
		sp := fmt.Sprintf("%s.steps.%d", jp, i)
		if i >= len(job.Steps) {
			sp = fmt.Sprintf("%s.finally.%d", jp, i-len(job.Steps))
			if s.Kind() == KindApproval {
				add(sp, "approval steps are not allowed in finally")
			}
			if s.Cache != nil {
				add(sp+".cache", "cache is not available on finally steps")
			}
		}
		if s.ID != "" {
			if ids[s.ID] {
				add(sp+".id", fmt.Sprintf("duplicate step id %q", s.ID))
			}
			ids[s.ID] = true
		}
		if s.If != "" {
			if err := ValidateCondition(s.If); err != nil {
				add(sp+".if", err.Error())
			}
		}
		if s.Run != "" && s.Uses != "" {
			add(sp, "a step sets either run or uses, not both")
		}
		kind := s.Kind()
		if s.NeedsContainer() {
			sawContainer = true
			needsContainer = true
		}
		if kind == KindApproval && sawContainer {
			add(sp, "approval steps must come before any step that runs in the job container")
		}
		if msg := checkWith(s, kind); msg != "" {
			add(sp+".with", msg)
		}
		if s.Cache != nil {
			for _, m := range stepCacheIssues(s, kind) {
				add(sp+".cache", m)
			}
		}
	}
	if needsContainer && job.Image == "" {
		add(jp+".image", "image is required when a job has steps that run in a container")
	}
	if job.Environment != "" {
		for _, t := range mapText(job.Env) {
			if secretRefRe.MatchString(t) {
				add(jp+".env", "a job with an environment passes secrets per step, name them under the step's secrets or env")
				break
			}
		}
	}
	return issues
}

// AppIssues lists what an app pipeline may not do; app saves apply it on top of Validate.
func AppIssues(def *Definition) []Issue {
	var out []Issue
	for name, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			if s.Kind() == KindNotify && s.With["channel"] != "" {
				out = append(out, Issue{Message: fmt.Sprintf("job %q: notify with.channel is only for project and instance pipelines", name), Severity: SeverityError})
			}
		}
	}
	return out
}

var knownKinds = []string{KindRun, KindTest, KindBuild, KindDeploy, KindPromote, KindRollback, KindNotify, KindApproval, KindArtifactUpload, KindArtifactDownload, KindBackup, KindRunJob, KindRelease}

func checkWith(s Step, kind string) string {
	if !slices.Contains(knownKinds, kind) {
		return fmt.Sprintf("unknown step kind %q (known: %s)", kind, strings.Join(knownKinds, ", "))
	}
	need := func(keys ...string) string {
		for _, k := range keys {
			if s.With[k] == "" {
				return fmt.Sprintf("%s step requires with.%s", kind, k)
			}
		}
		return ""
	}
	if slices.Contains([]string{KindDeploy, KindPromote, KindRollback, KindNotify, KindRunJob, KindBackup}, kind) {
		for _, k := range []string{"service", "from", "to", "app", "database", "target", "label", "command", "channel"} {
			if k == "command" && kind != KindRunJob {
				continue
			}
			if strings.Contains(s.With[k], "${{") {
				return fmt.Sprintf("with.%s must be a literal name, not an expression", k)
			}
		}
	}
	switch kind {
	case KindBuild:
		if s.With["files"] == "" {
			return ""
		}
		if strings.Contains(s.With["files"], "${{") {
			return "with.files must be literal paths, not an expression"
		}
		if _, err := buildFiles(s.With["files"]); err != nil {
			return err.Error()
		}
	case KindTest:
		return need("command")
	case KindBackup:
		return need("database", "target")
	case KindRunJob:
		return need("command")
	case KindRelease:
		return checkReleaseWith(s.With)
	case KindPromote:
		return need("from", "to")
	case KindNotify:
		if s.With["channel"] != "" && s.With["app"] != "" {
			return "notify takes with.channel or with.app, not both"
		}
		return need("message")
	case KindArtifactUpload:
		return need("name", "path")
	case KindArtifactDownload:
		return need("name")
	case KindApproval:
		if a := s.With["approvers"]; a != "" && !slices.Contains([]string{"deploy", "write", "root"}, a) {
			return "approvers must be one of deploy, write, root"
		}
		if t := s.With["timeout"]; t != "" {
			if _, err := time.ParseDuration(t); err != nil {
				return "timeout is not a valid duration"
			}
		}
	}
	return ""
}

func findCycle(def *Definition, names []string) string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var visit func(string) string
	visit = func(n string) string {
		color[n] = grey
		stack = append(stack, n)
		for _, d := range def.Jobs[n].Needs {
			if _, ok := def.Jobs[d]; !ok {
				continue
			}
			switch color[d] {
			case grey:
				i := slices.Index(stack, d)
				return strings.Join(append(slices.Clone(stack[i:]), d), " -> ")
			case white:
				if c := visit(d); c != "" {
					return c
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
		return ""
	}
	for _, n := range names {
		if color[n] == white {
			if c := visit(n); c != "" {
				return c
			}
		}
	}
	return ""
}

func artifactIssues(root *yaml.Node, jp string, job *Job) []Issue {
	var issues []Issue
	add := func(path, msg string) {
		issues = append(issues, Issue{Path: path, Line: lineFor(root, strings.Split(path, ".")), Message: msg})
	}
	for i, p := range job.Artifacts {
		if _, err := cleanArtifactPath(p); err != nil {
			add(fmt.Sprintf("%s.artifacts.%d", jp, i), err.Error())
		}
	}
	for i, r := range job.Reports {
		if r.Type != ReportJUnit && r.Type != ReportCoverage {
			add(fmt.Sprintf("%s.reports.%d.type", jp, i), "report type must be junit or coverage")
		}
		if _, _, err := splitReportPath(r.Path); err != nil {
			add(fmt.Sprintf("%s.reports.%d.path", jp, i), err.Error())
		}
	}
	if len(job.Artifacts)+len(job.Reports) > 0 {
		hasContainer := false
		for _, s := range job.Steps {
			hasContainer = hasContainer || s.NeedsContainer()
		}
		if !hasContainer {
			field := ".artifacts"
			if len(job.Artifacts) == 0 {
				field = ".reports"
			}
			add(jp+field, field[1:]+" need at least one step that runs in the job container")
		}
	}
	return issues
}

// stepCacheIssues checks a step's cache block; paths are workspace-relative literals.
func stepCacheIssues(s Step, kind string) []string {
	var out []string
	if kind != KindRun && kind != KindTest {
		out = append(out, "cache is only available on run and test steps")
	}
	if len(s.Cache.Paths) == 0 {
		out = append(out, "cache.paths must list at least one workspace path")
	}
	if _, err := cleanArtifactPaths(s.Cache.Paths); err != nil {
		out = append(out, strings.Replace(err.Error(), "artifact path", "cache path", 1))
	}
	if _, err := cleanArtifactPaths(s.Cache.Files); err != nil {
		out = append(out, strings.Replace(err.Error(), "artifact path", "cache file", 1))
	}
	return out
}
