package ciimport

import (
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/pipeline"
)

var (
	jobIDRe     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	ubuntuRe    = regexp.MustCompile(`^ubuntu-(\d\d\.\d\d)$`)
	runnerVarRe = regexp.MustCompile(`\b(GITHUB_[A-Z_]+|RUNNER_[A-Z_]+)\b|::(set-output|set-env|add-path|add-mask)`)
	secretText  = regexp.MustCompile(`secrets\.[A-Za-z_]`)
	hashFilesRe = regexp.MustCompile(`\$\{\{\s*hashFiles\(([^)]*)\)\s*\}\}`)
	cacheKeyBad = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)
)

func (c *conv) githubJobs(jobs *yaml.Node, def *pipeline.Definition, env scopeEnv, defaultDir string) {
	// ref: 627546d2fbaf
	list := pairs(jobs)
	ids, used := map[string]string{}, map[string]bool{}
	for _, p := range list {
		id := p.key
		if !jobIDRe.MatchString(id) {
			id = slug(id, "job")
		}
		ids[p.key] = unique(id, used)
		if ids[p.key] != p.key {
			c.partial(p.line, "jobs."+p.key, "renamed to "+ids[p.key])
		}
	}
	for _, p := range list {
		job := c.githubJob(p, ids, env, defaultDir)
		def.Jobs[ids[p.key]] = job
		def.JobOrder = append(def.JobOrder, ids[p.key])
	}
}

func (c *conv) githubJob(p pair, ids map[string]string, outer scopeEnv, defaultDir string) *pipeline.Job {
	path := "jobs." + p.key
	job := &pipeline.Job{}
	env := scopeEnv{}
	for k, v := range outer {
		env[k] = v
	}
	// env is read first so conditions and steps can see it whatever the key order.
	if n := lookup(p.val, "env"); n != nil {
		job.Env = c.githubEnv(pair{"env", n.Line, n}, path+".env", env)
	}
	var blockers, gates []pipeline.Step
	block := func(line int, what, note string) {
		c.unsupported(line, what, note)
		blockers = append(blockers, failStep(what, line))
	}
	var steps *yaml.Node
	image, hasContainer, reusable := "", false, false
	for _, f := range pairs(p.val) {
		name := path + "." + f.key
		s, isScalar := scalar(f.val)
		switch f.key {
		case "env":
		case "name":
			job.Name = literal(s)
			c.mapped(f.line, name, "")
		case "needs":
			list, ok := scalars(f.val)
			for _, n := range list {
				if id, known := ids[n]; known {
					job.Needs = append(job.Needs, id)
				} else {
					ok = false
				}
			}
			if ok {
				c.mapped(f.line, name, "")
			} else {
				block(f.line, name, "needs a job that does not exist")
			}
		case "if":
			v, err := c.condition(s, env)
			if err != nil || !isScalar {
				job.If = "false"
				c.unsupported(f.line, name, "condition not converted, the job is disabled with if: false")
				continue
			}
			job.If = v
			c.mapped(f.line, name, "")
		case "runs-on":
			if hasContainer {
				c.partial(f.line, name, "the container image is used")
				continue
			}
			image = c.runsOn(f, name, block)
		case "container":
			hasContainer = true
			image = c.container(f, name, env, block)
		case "timeout-minutes":
			if d, ok := minutes(s); ok {
				job.Timeout = d
				c.mapped(f.line, name, "")
			} else {
				c.unsupported(f.line, name, "not a whole number of minutes")
			}
		case "continue-on-error":
			if s == "true" || s == "false" {
				job.ContinueOnError = s == "true"
				c.mapped(f.line, name, "")
			} else {
				c.unsupported(f.line, name, "expressions have no equivalent")
			}
		case "strategy":
			c.strategy(f, name, job, block)
		case "environment":
			gates = append(gates, pipeline.Step{Name: "approve environment", Uses: pipeline.KindApproval})
			c.partial(f.line, name, "replaced by an approval step, environment secrets and rules are not carried over")
		case "defaults":
			if d := c.githubDefaults(f, name); d != "" {
				defaultDir = d
			}
		case "steps":
			steps = f.val
		case "uses":
			reusable = true
			block(f.line, name, "reusable workflows are not converted")
		default:
			c.unsupported(f.line, name, "no equivalent for this job key")
		}
	}
	checkout := false
	var body []pipeline.Step
	if steps != nil && steps.Kind == yaml.SequenceNode {
		body, checkout = c.githubSteps(steps, path, env, defaultDir)
	} else if !reusable {
		block(p.line, path+".steps", "no step list")
	}
	job.Checkout = &checkout
	job.Steps = append(append(gates, blockers...), body...)
	if len(job.Steps) == len(gates) {
		job.Steps = append(job.Steps, pipeline.Step{Name: "no commands", Run: "true"})
	}
	if image == "" {
		image = c.image()
	}
	job.Image = image
	return job
}

type blockFunc func(line int, what, note string)

func (c *conv) runsOn(f pair, name string, block blockFunc) string {
	labels, ok := scalars(f.val)
	if !ok || len(labels) != 1 {
		c.unsupported(f.line, name, "runner labels and groups are not converted, set node or a runner pool by hand")
		return c.image()
	}
	switch l := labels[0]; {
	case l == "ubuntu-latest":
		c.partial(f.line, name, "runs in "+c.image()+", which lacks the tools preinstalled on hosted runners")
	case ubuntuRe.MatchString(l):
		c.partial(f.line, name, "runs in the plain ubuntu image of that release, without preinstalled tools")
		return "ubuntu:" + ubuntuRe.FindStringSubmatch(l)[1]
	case strings.HasPrefix(l, "windows") || strings.HasPrefix(l, "macos"):
		block(f.line, name, "only Linux containers are available")
	default:
		c.partial(f.line, name, "runner label is not converted, the default image is used")
	}
	return c.image()
}

func (c *conv) container(f pair, name string, env scopeEnv, block blockFunc) string {
	img, ok := scalar(f.val)
	if !ok {
		for _, p := range pairs(f.val) {
			if p.key == "image" {
				img, _ = scalar(p.val)
			} else {
				c.unsupported(p.line, name+"."+p.key, "no equivalent")
			}
		}
	}
	v, bad := c.text(img, env, false)
	if v == "" || len(bad) > 0 || strings.Contains(v, "secrets.") {
		block(f.line, name, "image could not be converted")
		return ""
	}
	if v != img || strings.Contains(v, "${{") {
		c.partial(f.line, name, "check that the image expression resolves at run time")
	} else {
		c.mapped(f.line, name, "")
	}
	return v
}

func (c *conv) strategy(f pair, name string, job *pipeline.Job, block blockFunc) {
	for _, p := range pairs(f.val) {
		if p.key != "matrix" {
			c.unsupported(p.line, name+"."+p.key, "no equivalent")
			continue
		}
		m := &pipeline.Matrix{Vars: map[string]pipeline.StringList{}}
		ok := p.val.Kind == yaml.MappingNode
		for _, v := range pairs(p.val) {
			if v.key == "include" || v.key == "exclude" {
				var entries []map[string]string
				ok = ok && v.val.Kind == yaml.SequenceNode
				for _, item := range v.val.Content {
					entry := map[string]string{}
					for _, kv := range pairs(item) {
						s, isScalar := scalar(kv.val)
						ok = ok && isScalar && !strings.Contains(s, "${{")
						entry[kv.key] = s
					}
					ok = ok && len(entry) > 0
					entries = append(entries, entry)
				}
				if v.key == "include" {
					m.Include = entries
				} else {
					m.Exclude = entries
				}
				continue
			}
			list, isList := scalars(v.val)
			ok = ok && isList && v.val.Kind == yaml.SequenceNode && len(list) > 0 &&
				!strings.Contains(strings.Join(list, " "), "${{")
			m.Vars[v.key] = list
		}
		if _, err := m.Expand(); !ok || err != nil {
			block(p.line, name+".matrix", "only literal value lists within the combination limit are converted")
			continue
		}
		job.Matrix = m
		if len(m.Include) > 0 && len(m.Vars) > 0 {
			c.partial(p.line, name+".matrix", "include entries add combinations, they never extend existing ones")
		} else {
			c.mapped(p.line, name+".matrix", "")
		}
	}
}

func (c *conv) githubSteps(seq *yaml.Node, jobPath string, env scopeEnv, defaultDir string) ([]pipeline.Step, bool) {
	var out []pipeline.Step
	var cache *pipeline.StepCacheSpec
	cacheLine, checkout := 0, false
	used := map[string]bool{}
	for i, n := range seq.Content {
		path := jobPath + ".steps"
		if n.Kind != yaml.MappingNode {
			c.unsupported(n.Line, path, "step is not a mapping")
			out = append(out, failStep("step", n.Line))
			continue
		}
		if uses, ok := scalar(lookup(n, "uses")); ok && uses != "" {
			action, _, _ := strings.Cut(uses, "@")
			switch action {
			case "actions/checkout":
				if c.checkoutStep(n, path, uses) {
					checkout = true
					if i > 0 {
						c.partial(n.Line, path+" uses "+uses, "the checkout happens before the first step")
					}
					continue
				}
			case "actions/cache":
				if spec := c.cacheStep(n, path, uses); spec != nil {
					cache, cacheLine = spec, n.Line
					continue
				}
			case "actions/upload-artifact", "actions/download-artifact":
				if s, ok := c.artifactStep(n, path, uses, action); ok {
					out = append(out, s)
					continue
				}
			default:
				c.unsupported(n.Line, path+" uses "+uses, "actions are not run, replace the step with commands")
			}
			out = append(out, failStep("uses "+uses, n.Line))
			continue
		}
		s := c.runStep(n, path, env, defaultDir, used)
		if cache != nil && s.Uses == "" {
			s.Cache, cache = cache, nil
		}
		out = append(out, s)
	}
	if cache != nil {
		c.unsupported(cacheLine, jobPath+" actions/cache", "no later run step to attach the cache to")
	}
	return out, checkout
}

// stepKeys reports the keys of an action step other than the ones understood.
func (c *conv) stepKeys(n *yaml.Node, path, uses string) {
	for _, p := range pairs(n) {
		switch p.key {
		case "uses", "with", "name":
		default:
			c.unsupported(p.line, path+" "+uses+" "+p.key, "not applied to the converted step")
		}
	}
}

func (c *conv) checkoutStep(n *yaml.Node, path, uses string) bool {
	ok := true
	for _, p := range pairs(lookup(n, "with")) {
		switch p.key {
		case "repository", "ref", "path", "token", "ssh-key":
			c.unsupported(p.line, path+" "+uses+" with."+p.key, "only the triggering commit of this repository is checked out")
			ok = false
		default:
			c.unsupported(p.line, path+" "+uses+" with."+p.key, "checkout option is not applied")
		}
	}
	if ok {
		c.stepKeys(n, path, uses)
		c.mapped(n.Line, path+" uses "+uses, "built in checkout")
	}
	return ok
}

func (c *conv) cacheStep(n *yaml.Node, path, uses string) *pipeline.StepCacheSpec {
	spec := &pipeline.StepCacheSpec{}
	name := path + " uses " + uses
	for _, p := range pairs(lookup(n, "with")) {
		s, _ := scalar(p.val)
		switch p.key {
		case "path":
			for _, l := range strings.Fields(s) {
				if !workspacePath(l) {
					c.unsupported(p.line, name+" with.path", "only literal paths inside the workspace can be cached")
					return nil
				}
				spec.Paths = append(spec.Paths, l)
			}
		case "key":
			for _, m := range hashFilesRe.FindAllStringSubmatch(s, -1) {
				for _, f := range strings.Split(m[1], ",") {
					if f = strings.Trim(strings.TrimSpace(f), `'"`); workspacePath(f) {
						spec.Files = append(spec.Files, f)
					} else {
						c.unsupported(p.line, name+" with.key", "hashFiles patterns are not converted, list the files")
					}
				}
			}
			key := strings.Trim(cacheKeyBad.ReplaceAllString(exprRe.ReplaceAllString(s, ""), "-"), "-")
			spec.Key = key[:min(len(key), 100)]
		default:
			c.unsupported(p.line, name+" with."+p.key, "no equivalent")
		}
	}
	if len(spec.Paths) == 0 {
		c.unsupported(n.Line, name, "no usable path")
		return nil
	}
	c.stepKeys(n, path, uses)
	c.partial(n.Line, name, "converted to the cache of the next run step, check the key")
	return spec
}

func (c *conv) artifactStep(n *yaml.Node, path, uses, action string) (pipeline.Step, bool) {
	name := path + " uses " + uses
	kind := pipeline.KindArtifactUpload
	if action == "actions/download-artifact" {
		kind = pipeline.KindArtifactDownload
	}
	with := map[string]string{}
	for _, p := range pairs(lookup(n, "with")) {
		s, _ := scalar(p.val)
		switch {
		case p.key == "name" && s != "" && !strings.Contains(s, "${{"):
			with["name"] = s
		case p.key == "path" && kind == pipeline.KindArtifactUpload && workspacePath(strings.TrimSpace(s)):
			with["path"] = filepath.ToSlash(strings.TrimSpace(s))
		default:
			c.unsupported(p.line, name+" with."+p.key, "no equivalent")
		}
	}
	if with["name"] == "" || (kind == pipeline.KindArtifactUpload && with["path"] == "") {
		c.unsupported(n.Line, name, "needs a literal name, and for upload one literal path")
		return pipeline.Step{}, false
	}
	c.stepKeys(n, path, uses)
	c.partial(n.Line, name, "built in artifact step, retention and layout differ")
	label, _ := scalar(lookup(n, "name"))
	return pipeline.Step{Name: literal(label), Uses: kind, With: with}, true
}

func (c *conv) runStep(n *yaml.Node, path string, outer scopeEnv, dir string, used map[string]bool) pipeline.Step {
	var s pipeline.Step
	env := scopeEnv{}
	for k, v := range outer {
		env[k] = v
	}
	if e := lookup(n, "env"); e != nil {
		s.Env = c.githubEnv(pair{"env", e.Line, e}, path+".env", scopeEnv{})
	}
	script, line, broken := "", n.Line, ""
	for _, p := range pairs(n) {
		name := path + "." + p.key
		v, isScalar := scalar(p.val)
		switch p.key {
		case "env", "uses":
		case "run":
			script, line = v, p.line
		case "name":
			s.Name = literal(v)
			c.mapped(p.line, name, "")
		case "id":
			if jobIDRe.MatchString(v) && !used[v] {
				s.ID, used[v] = v, true
				c.mapped(p.line, name, "")
			} else {
				c.unsupported(p.line, name, "id is duplicated or uses characters that are not allowed")
			}
		case "if":
			cond, err := c.condition(v, env)
			if err != nil || !isScalar {
				s.If = "false"
				c.unsupported(p.line, name, "condition not converted, the step is disabled with if: false")
				continue
			}
			s.If = cond
			c.mapped(p.line, name, "")
		case "timeout-minutes":
			if d, ok := minutes(v); ok {
				s.Timeout = d
				c.mapped(p.line, name, "")
			} else {
				c.unsupported(p.line, name, "not a whole number of minutes")
			}
		case "continue-on-error":
			if v == "true" || v == "false" {
				s.ContinueOnError = v == "true"
				c.mapped(p.line, name, "")
			} else {
				c.unsupported(p.line, name, "expressions have no equivalent")
			}
		case "shell":
			if v == "bash" || v == "sh" {
				c.partial(p.line, name, "the script runs in the shell of the job image")
			} else {
				broken = "shell"
				c.unsupported(p.line, name, "only sh and bash scripts are converted")
			}
		case "working-directory":
			if workspacePath(v) {
				dir = v
				c.mapped(p.line, name, "")
			} else {
				broken = "working directory"
				c.unsupported(p.line, name, "only literal paths inside the workspace are converted")
			}
		default:
			c.unsupported(p.line, name, "no equivalent for this step key")
		}
	}
	body, bad := c.text(script, env, true)
	switch {
	case strings.TrimSpace(script) == "":
		broken = "step without a command"
		c.unsupported(line, path, "step has neither run nor uses")
	case len(bad) > 0:
		broken = "run expression"
		c.unsupported(line, path+" run expression", "no equivalent for "+strings.Join(bad, ", ")+", the step fails until rewritten")
	}
	if broken != "" {
		f := failStep(broken, line)
		f.If = s.If
		return f
	}
	c.scriptNotes(line, path+".run", body)
	if dir != "" {
		body = "cd " + shellQuote(dir) + "\n" + body
	}
	s.Run = body
	return s
}

// scriptNotes flags runner features a script relies on.
func (c *conv) scriptNotes(line int, name, body string) {
	seen := map[string]bool{}
	for _, m := range runnerVarRe.FindAllString(body, -1) {
		if !seen[m] {
			seen[m] = true
			c.unsupported(line, name+" "+m, "this runner variable or command does not exist here")
		}
	}
	if secretText.MatchString(exprRe.ReplaceAllString(body, "")) {
		c.partial(line, name, "text like secrets.NAME is treated as a secret reference")
	}
	c.mapped(line, name, "")
}
