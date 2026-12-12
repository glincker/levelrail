package ciimport

import (
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/pipeline"
)

func discoverGitLab(dir string) ([]string, error) {
	// ref: 3c80c4e3bf09
	return listFiles(dir, func(n string) bool { return n == ".gitlab-ci.yml" || n == ".gitlab-ci.yaml" })
}

var (
	// glRuleRe matches the only rule conditions that convert: one predefined variable
	// compared to a quoted literal, or a bare $CI_COMMIT_TAG.
	glRuleRe   = regexp.MustCompile(`^\$(CI_COMMIT_BRANCH|CI_PIPELINE_SOURCE|CI_COMMIT_REF_NAME)\s*==\s*["']([A-Za-z0-9._/-]+)["']$`)
	glSourceOf = map[string]string{"push": "push", "merge_request_event": "pull_request", "schedule": "schedule", "web": "manual", "api": "webhook"}
	glReserved = map[string]bool{
		"stages": true, "variables": true, "default": true, "workflow": true, "include": true, "image": true, "services": true,
		"before_script": true, "after_script": true, "cache": true,
	}
)

type gitlab struct {
	*conv
	def      *pipeline.Definition
	image    string
	services []pipeline.Service
	before   []string
	after    []string
	stages   []string
}

func convertGitLab(data []byte, c *conv) *pipeline.Definition {
	root := parseRoot(data, c)
	if root == nil {
		return nil
	}
	g := &gitlab{conv: c, stages: []string{".pre", "build", "test", "deploy", ".post"}, def: &pipeline.Definition{
		Version: pipeline.SchemaVersion, Name: slug(strings.TrimLeft(strings.TrimSuffix(filepath.Base(c.file), filepath.Ext(c.file)), "."), "pipeline"),
		Jobs: map[string]*pipeline.Job{},
	}}
	var jobs []pair
	for _, p := range pairs(root) {
		switch {
		case p.key == "stages":
			if list, ok := scalars(p.val); ok && len(list) > 0 {
				g.stages = list
				c.mapped(p.line, "stages", "")
			} else {
				c.unsupported(p.line, "stages", "unexpected shape, default stages used")
			}
		case p.key == "variables":
			g.def.Env = g.variables(p, "variables")
		case p.key == "default":
			g.defaults(p)
		case p.key == "image", p.key == "services", p.key == "before_script", p.key == "after_script":
			g.setDefault(p)
		case p.key == "cache":
			c.partial(p.line, "cache", "not converted, jobs run without a cache")
		case p.key == "workflow", p.key == "include":
			c.unsupported(p.line, p.key, "not converted, the pipeline may run more often or miss shared jobs")
		case strings.HasPrefix(p.key, "."):
			c.partial(p.line, p.key, "hidden template job is not used, extends is not converted")
		default:
			jobs = append(jobs, p)
		}
	}
	g.def.Stages = g.stages
	g.def.On = pipeline.Triggers{Push: &pipeline.RefTrigger{}, PullRequest: &pipeline.PRTrigger{}, Tag: &pipeline.TagTrigger{}}
	c.partial(1, "triggers", "starts on every push, tag and merge request, narrow it with the job rules")
	used := map[string]bool{}
	ids := map[string]string{}
	for _, p := range jobs {
		ids[p.key] = unique(slug(p.key, "job"), used)
	}
	for _, p := range jobs {
		g.job(ids[p.key], p, ids)
	}
	if len(g.def.Jobs) == 0 {
		c.unsupported(1, "jobs", "no job could be converted")
		return nil
	}
	return g.def
}

func (g *gitlab) defaults(p pair) {
	for _, f := range pairs(p.val) {
		if f.key == "image" || f.key == "services" || f.key == "before_script" || f.key == "after_script" {
			g.setDefault(f)
		} else {
			g.unsupported(f.line, "default."+f.key, "no equivalent")
		}
	}
}

func (g *gitlab) setDefault(p pair) {
	switch p.key {
	case "image":
		g.image = g.imageOf(p)
	case "services":
		g.services = g.serviceList(p)
	case "before_script":
		g.before, _ = scalars(p.val)
	case "after_script":
		g.after, _ = scalars(p.val)
	}
}

// imageOf reads an image given as a string or as a mapping with name.
func (g *gitlab) imageOf(p pair) string {
	v, ok := scalar(p.val)
	if !ok {
		v, ok = scalar(lookup(p.val, "name"))
		if ep := lookup(p.val, "entrypoint"); ep != nil {
			g.unsupported(ep.Line, p.key+".entrypoint", "entrypoint override is not converted")
			return ""
		}
	}
	if !ok || v == "" || strings.Contains(v, "$") {
		g.unsupported(p.line, p.key, "image is missing or computed")
		return ""
	}
	return v
}

func (g *gitlab) serviceList(p pair) []pipeline.Service {
	var out []pipeline.Service
	if p.val == nil || p.val.Kind != yaml.SequenceNode {
		g.unsupported(p.line, "services", "unexpected shape")
		return nil
	}
	for _, item := range p.val.Content {
		img, alias := item, ""
		if item.Kind == yaml.MappingNode {
			img = lookup(item, "name")
			alias, _ = scalar(lookup(item, "alias"))
			if lookup(item, "command") != nil || lookup(item, "entrypoint") != nil {
				g.unsupported(item.Line, "services", "command and entrypoint are not converted")
				continue
			}
		}
		v, ok := scalar(img)
		if !ok || v == "" || strings.Contains(v, "$") {
			g.unsupported(item.Line, "services", "image is missing or computed")
			continue
		}
		name := alias
		if name == "" {
			name = v[strings.LastIndex(v, "/")+1:]
			name, _, _ = strings.Cut(name, ":")
		}
		out = append(out, pipeline.Service{Name: slug(name, "svc"), Image: v})
		g.mapped(item.Line, "services."+name, "")
	}
	return out
}

func (g *gitlab) variables(p pair, path string) map[string]string {
	out := map[string]string{}
	for _, e := range pairs(p.val) {
		name := path + "." + e.key
		v, ok := scalar(e.val)
		if !ok {
			v, ok = scalar(lookup(e.val, "value"))
		}
		switch {
		case !identRe.MatchString(e.key) || !ok || strings.Contains(v, "${{"):
			g.unsupported(e.line, name, "not a plain name and value")
		case strings.Contains(v, "$"):
			g.unsupported(e.line, name, "value refers to another variable, not converted")
		default:
			if sv, done := g.envValue(e.line, name, e.key, v); done {
				out[e.key] = sv
			} else {
				out[e.key] = v
				g.mapped(e.line, name, "")
			}
		}
	}
	return out
}

// job converts one job. Anything the engine cannot do the same way makes the
// job fail or stay disabled, never run differently.
func (g *gitlab) job(id string, p pair, ids map[string]string) {
	path := "jobs." + p.key
	j := &pipeline.Job{Name: p.key, Stage: "test", Image: g.image, Services: g.services}
	var script []string
	disabled := false
	hasScript := false
	when := "on_success"
	before, after := g.before, g.after
	var rules *yaml.Node
	for _, f := range pairs(p.val) {
		switch f.key {
		case "stage":
			j.Stage, _ = scalar(f.val)
		case "image":
			j.Image = g.imageOf(f)
		case "services":
			j.Services = g.serviceList(f)
		case "script":
			hasScript = true
			var ok bool
			if script, ok = scalars(f.val); !ok {
				disabled = true
				g.unsupported(f.line, path+".script", "only plain command lines are converted")
			}
		case "before_script":
			before, _ = scalars(f.val)
		case "after_script":
			after, _ = scalars(f.val)
		case "variables":
			j.Env = g.variables(f, path+".variables")
		case "needs":
			g.needs(f, path, j, ids)
		case "allow_failure":
			if v, _ := scalar(f.val); v == "true" {
				j.ContinueOnError = true
			}
			g.mapped(f.line, path+".allow_failure", "")
		case "when":
			when, _ = scalar(f.val)
		case "rules":
			rules = f.val
		case "artifacts":
			g.artifacts(f, path, j)
		case "tags", "cache", "interruptible", "coverage", "resource_group", "dependencies":
			g.partial(f.line, path+"."+f.key, "not converted, the job runs without it")
		default:
			disabled = true
			g.unsupported(f.line, path+"."+f.key, "no equivalent, the job is disabled")
		}
	}
	if !hasScript {
		g.unsupported(p.line, path, "no script, the job is disabled")
		disabled = true
	}
	if !slicesHas(g.stages, j.Stage) {
		g.unsupported(p.line, path+".stage", "stage is not listed in stages, the job is disabled")
		disabled = true
	}
	cond := g.condition(path, p.line, when, rules)
	if disabled {
		cond = "false"
	}
	j.If = cond
	if j.Image == "" || strings.Contains(strings.Join(script, "\n"), "${{") {
		g.unsupported(p.line, path, "image missing or script looks like an expression")
		j.Image = g.conv.image()
		j.Steps = []pipeline.Step{failStep(path, p.line)}
	} else {
		body := strings.Join(append(append([]string{}, before...), script...), "\n")
		if m := ciVarRe.FindStringSubmatch(body); m != nil {
			g.partial(p.line, path, m[1]+" is not set here, use the pipeline variables instead")
		}
		j.Steps = []pipeline.Step{{Name: p.key, Run: "set -e\n" + body}}
		if len(after) > 0 {
			j.Finally = []pipeline.Step{{Name: "after_script", Run: strings.Join(after, "\n")}}
		}
		g.mapped(p.line, path, "")
	}
	g.def.Jobs[id] = j
	g.def.JobOrder = append(g.def.JobOrder, id)
}

func slicesHas(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (g *gitlab) needs(f pair, path string, j *pipeline.Job, ids map[string]string) {
	var names []string
	for _, item := range f.val.Content {
		n, ok := scalar(item)
		if !ok {
			n, ok = scalar(lookup(item, "job"))
			if a, _ := scalar(lookup(item, "artifacts")); a == "false" {
				g.partial(item.Line, path+".needs", "artifacts: false is ignored, artifacts are restored")
			}
		}
		id, known := ids[n]
		if !ok || !known {
			g.unsupported(item.Line, path+".needs", "needs a job that is not in this file")
			j.Needs = append(j.Needs, "missing-"+slug(n, "job"))
			continue
		}
		names = append(names, id)
	}
	j.Needs = append(j.Needs, names...)
	g.partial(f.line, path+".needs", "stage order still applies, the job never starts earlier than in GitLab")
}

func (g *gitlab) artifacts(f pair, path string, j *pipeline.Job) {
	for _, a := range pairs(f.val) {
		switch a.key {
		case "paths":
			list, _ := scalars(a.val)
			for _, pth := range list {
				if !workspacePath(strings.TrimSuffix(pth, "/")) {
					g.unsupported(a.line, path+".artifacts.paths", pth+" is not a plain workspace path, left out")
					continue
				}
				j.Artifacts = append(j.Artifacts, strings.TrimSuffix(pth, "/"))
			}
			g.mapped(a.line, path+".artifacts.paths", "")
		case "expire_in", "name", "when", "expose_as":
			g.partial(a.line, path+".artifacts."+a.key, "ignored")
		default:
			g.unsupported(a.line, path+".artifacts."+a.key, "not converted")
		}
	}
}

// condition turns when and rules into an if expression. It is false for any
// shape it cannot express.
func (g *gitlab) condition(path string, line int, when string, rules *yaml.Node) string {
	switch when {
	case "never":
		g.mapped(line, path+".when", "")
		return "false"
	case "on_success", "":
	case "always":
		return "always()"
	case "on_failure":
		return "failure()"
	default:
		g.unsupported(line, path+".when", when+" is not converted, the job is disabled")
		return "false"
	}
	if rules == nil || rules.Kind != yaml.SequenceNode {
		return ""
	}
	var hits, earlier []string
	for _, r := range rules.Content {
		cond, ok := g.ruleCond(r)
		w, _ := scalar(lookup(r, "when"))
		if !ok || (w != "" && w != "never" && w != "on_success") || lookup(r, "changes") != nil || lookup(r, "variables") != nil {
			g.unsupported(r.Line, path+".rules", "rule not converted, the job is disabled")
			return "false"
		}
		prior := ""
		if len(earlier) > 0 {
			prior = " && !(" + strings.Join(earlier, " || ") + ")"
		}
		if w != "never" {
			hits = append(hits, "("+cond+prior+")")
		}
		earlier = append(earlier, cond)
	}
	g.mapped(rules.Line, path+".rules", "")
	if len(hits) == 0 {
		return "false"
	}
	return "success() && (" + strings.Join(hits, " || ") + ")"
}

// ruleCond converts one rule's if into a pipeline expression.
func (g *gitlab) ruleCond(r *yaml.Node) (string, bool) {
	ifs, ok := scalar(lookup(r, "if"))
	if !ok {
		return "", false
	}
	ifs = strings.TrimSpace(ifs)
	if ifs == "$CI_COMMIT_TAG" {
		return "trigger == 'tag'", true
	}
	m := glRuleRe.FindStringSubmatch(ifs)
	if m == nil {
		return "", false
	}
	switch m[1] {
	case "CI_PIPELINE_SOURCE":
		t, known := glSourceOf[m[2]]
		return "trigger == '" + t + "'", known
	default:
		return "branch == '" + m[2] + "'", true
	}
}
