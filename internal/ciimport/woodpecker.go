package ciimport

import (
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/pipeline"
)

func yamlName(n string) bool { return strings.HasSuffix(n, ".yml") || strings.HasSuffix(n, ".yaml") }

func discoverWoodpecker(dir string) ([]string, error) {
	// ref: 00af4ea3194a
	if d := filepath.Join(dir, ".woodpecker"); isDir(d) {
		dir = d
	}
	inFolder := filepath.Base(dir) == ".woodpecker"
	return listFiles(dir, func(n string) bool {
		return yamlName(n) && (inFolder || strings.HasPrefix(n, ".woodpecker."))
	})
}

func discoverDrone(dir string) ([]string, error) {
	return listFiles(dir, func(n string) bool { return n == ".drone.yml" || n == ".drone.yaml" })
}

func convertWoodpecker(data []byte, c *conv) *pipeline.Definition {
	return convertStepCI(data, c, false)
}

func convertDrone(data []byte, c *conv) *pipeline.Definition { return convertStepCI(data, c, true) }

var (
	ciVarRe     = regexp.MustCompile(`\$\{?((?:CI|DRONE)_[A-Z0-9_]+)`)
	ciEventName = map[string]string{"push": "push", "pull_request": "pull_request", "tag": "tag", "cron": "schedule", "manual": "manual"}
)

// stepCI converts the Woodpecker and Drone format: a list of steps that each
// run in their own image.
type stepCI struct {
	*conv
	def      *pipeline.Definition
	drone    bool
	matrix   *pipeline.Matrix
	services []pipeline.Service
	checkout bool
}

type ciStep struct {
	name string
	line int
	node *yaml.Node
}

func convertStepCI(data []byte, c *conv, drone bool) *pipeline.Definition {
	root := parseRoot(data, c)
	if root == nil {
		return nil
	}
	base := strings.TrimLeft(strings.TrimSuffix(filepath.Base(c.file), filepath.Ext(c.file)), ".")
	s := &stepCI{conv: c, drone: drone, checkout: true, def: &pipeline.Definition{
		Version: pipeline.SchemaVersion, Name: slug(base, "pipeline"), Jobs: map[string]*pipeline.Job{},
	}}
	var steps *yaml.Node
	var svcs, when *yaml.Node
	for _, p := range pairs(root) {
		switch p.key {
		case "kind":
			if v, _ := scalar(p.val); v != "pipeline" {
				c.unsupported(p.line, "kind", "only kind: pipeline is converted")
				return nil
			}
		case "type":
			if v, _ := scalar(p.val); v != "docker" && v != "" {
				c.unsupported(p.line, "type", "only docker pipelines are converted")
				return nil
			}
		case "name":
			if v, ok := scalar(p.val); ok && v != "" {
				s.def.Name = slug(v, "pipeline")
				c.mapped(p.line, "name", "")
			}
		case "steps", "pipeline":
			steps = p.val
		case "services":
			svcs = p.val
		case "when", "trigger":
			when = p.val
		case "matrix":
			s.matrixDef(p)
		case "clone", "skip_clone":
			s.cloneOpts(p)
		case "depends_on":
			c.unsupported(p.line, p.key, "dependencies between workflow files are not converted")
		default:
			c.unsupported(p.line, p.key, "no equivalent for this key")
		}
	}
	s.triggers(when)
	if svcs != nil {
		s.serviceList(svcs)
	}
	s.convertSteps(steps)
	if len(s.def.Jobs) == 0 {
		c.unsupported(1, "steps", "no step could be converted")
		return nil
	}
	return s.def
}

func (s *stepCI) cloneOpts(p pair) {
	if v, ok := scalar(p.val); ok && p.key == "skip_clone" && v == "true" {
		s.checkout = false
		s.mapped(p.line, p.key, "")
		return
	}
	for _, f := range pairs(p.val) {
		if v, _ := scalar(f.val); f.key == "disable" && v == "true" {
			s.checkout = false
			s.mapped(f.line, "clone.disable", "")
		} else {
			s.unsupported(f.line, "clone."+f.key, "only the triggering commit is checked out")
		}
	}
}

func (s *stepCI) matrixDef(p pair) {
	m := &pipeline.Matrix{Vars: map[string]pipeline.StringList{}}
	ok := p.val.Kind == yaml.MappingNode
	for _, v := range pairs(p.val) {
		if v.key == "include" {
			for _, item := range v.val.Content {
				entry := map[string]string{}
				for _, kv := range pairs(item) {
					val, isScalar := scalar(kv.val)
					ok = ok && isScalar && identRe.MatchString(kv.key)
					entry[kv.key] = val
				}
				m.Include = append(m.Include, entry)
			}
			continue
		}
		list, isList := scalars(v.val)
		ok = ok && isList && len(list) > 0 && identRe.MatchString(v.key)
		m.Vars[v.key] = list
	}
	if _, err := m.Expand(); !ok || err != nil || len(m.Vars) == 0 {
		s.unsupported(p.line, "matrix", "only literal value lists within the combination limit are converted")
		return
	}
	s.matrix = m
	s.mapped(p.line, "matrix", "")
}

// triggers reads the workflow level conditions into on. A filter that cannot
// be kept leaves the trigger off, so the pipeline never starts more often.
func (s *stepCI) triggers(when *yaml.Node) {
	on := &s.def.On
	defer func() {
		if on.IsEmpty() {
			on.Manual = &pipeline.ManualTrigger{}
			s.partial(1, "triggers", "no trigger could be converted, the pipeline starts manually only")
		}
	}()
	events := []string{"push", "pull_request"}
	var branches []string
	line := 1
	if when != nil {
		line = when.Line
		maps := []*yaml.Node{when}
		if when.Kind == yaml.SequenceNode {
			maps = when.Content
		}
		if len(maps) != 1 || maps[0].Kind != yaml.MappingNode {
			s.unsupported(line, "when", "alternative condition lists are not converted, triggers left off")
			return
		}
		for _, f := range pairs(maps[0]) {
			list, ok := scalars(f.val)
			switch f.key {
			case "event":
				events = list
				if !ok {
					s.unsupported(f.line, "when.event", "unexpected shape, triggers left off")
					return
				}
			case "branch":
				if !ok {
					inc := lookup(f.val, "include")
					list, ok = scalars(inc)
					if inc == nil || lookup(f.val, "exclude") != nil || !ok {
						s.unsupported(f.line, "when.branch", "exclude lists have no equivalent, triggers left off")
						return
					}
				}
				branches = list
			case "status":
			default:
				s.unsupported(f.line, "when."+f.key, "not converted, triggers left off")
				return
			}
		}
	}
	for _, e := range events {
		switch e {
		case "push":
			on.Push = &pipeline.RefTrigger{Branches: branches}
		case "pull_request":
			on.PullRequest = &pipeline.PRTrigger{Branches: branches}
		case "tag":
			on.Tag = &pipeline.TagTrigger{}
		case "manual":
			on.Manual = &pipeline.ManualTrigger{}
		case "cron":
			s.partial(line, "when.event cron", "schedules are set under on.schedule, add the cron expression by hand")
		default:
			s.unsupported(line, "when.event "+e, "no equivalent, left off")
		}
	}
	if when == nil {
		s.partial(line, "triggers", "no event filter, push and pull request are used")
	} else {
		s.mapped(line, "triggers", "")
	}
}

func (s *stepCI) serviceList(n *yaml.Node) {
	for _, e := range s.namedSteps(n) {
		svc := pipeline.Service{Name: slug(e.name, "svc")}
		for _, p := range pairs(e.node) {
			switch p.key {
			case "name":
			case "image":
				svc.Image, _ = scalar(p.val)
			case "environment":
				svc.Env = s.ciEnv(p, "services."+e.name)
			case "ports":
				s.partial(p.line, "services."+e.name+".ports", "not published, reach the service by its name")
			default:
				s.unsupported(p.line, "services."+e.name+"."+p.key, "no equivalent")
			}
		}
		if svc.Image == "" || strings.Contains(svc.Image, "$") {
			s.unsupported(e.line, "services."+e.name, "service not converted, image missing or computed")
			continue
		}
		s.services = append(s.services, svc)
		s.mapped(e.line, "services."+e.name, "")
	}
}

// namedSteps lists steps given as a mapping of name to step or as a list.
func (s *stepCI) namedSteps(n *yaml.Node) []ciStep {
	var out []ciStep
	switch {
	case n == nil:
	case n.Kind == yaml.MappingNode:
		for _, p := range pairs(n) {
			out = append(out, ciStep{p.key, p.line, p.val})
		}
	case n.Kind == yaml.SequenceNode:
		for _, item := range n.Content {
			name, _ := scalar(lookup(item, "name"))
			out = append(out, ciStep{name, item.Line, item})
		}
	}
	for i := range out {
		if out[i].name == "" {
			out[i].name = "step"
		}
	}
	return out
}

func (s *stepCI) convertSteps(n *yaml.Node) {
	var open *pipeline.Job
	var openImage, prev string
	used := map[string]bool{}
	for _, e := range s.namedSteps(n) {
		step, image := s.step(e)
		if open == nil || image != openImage {
			id := unique(slug(e.name, "step"), used)
			checkout := s.checkout
			open = &pipeline.Job{Name: e.name, Image: image, Checkout: &checkout, Services: s.services}
			if prev != "" {
				open.Needs = pipeline.StringList{prev}
				s.partial(e.line, "steps."+e.name, "runs in a separate job, files from earlier steps with another image are not shared")
			}
			if s.matrix != nil {
				m := *s.matrix
				open.Matrix = &m
			}
			s.def.Jobs[id] = open
			s.def.JobOrder = append(s.def.JobOrder, id)
			prev, openImage = id, image
		}
		open.Steps = append(open.Steps, step)
	}
}

// step converts one step and returns the image it needs.
func (s *stepCI) step(e ciStep) (pipeline.Step, string) {
	path := "steps." + e.name
	st := pipeline.Step{Name: e.name}
	var image string
	var commands []string
	bad := false
	for _, p := range pairs(e.node) {
		switch p.key {
		case "name", "pull":
		case "image":
			image, _ = scalar(p.val)
		case "commands", "command":
			commands, _ = scalars(p.val)
		case "environment":
			st.Env = s.ciEnv(p, path)
		case "secrets":
			names, _ := scalars(p.val)
			for _, n := range names {
				st.Secrets = append(st.Secrets, strings.ToUpper(n))
				s.secret(strings.ToUpper(n))
			}
			s.mapped(p.line, path+".secrets", "")
		case "failure":
			if v, _ := scalar(p.val); v == "ignore" {
				st.ContinueOnError = true
			}
			s.mapped(p.line, path+".failure", "")
		case "when":
			st.If = s.stepCondition(p, path)
		case "depends_on":
			s.partial(p.line, path+".depends_on", "steps run in file order")
		default:
			s.unsupported(p.line, path+"."+p.key, "no equivalent")
			bad = true
		}
	}
	if s.matrix != nil {
		image = s.matrixText(image)
	}
	if image == "" || strings.Contains(strings.ReplaceAll(image, "${{ matrix.", ""), "$") {
		s.unsupported(e.line, path, "image is missing or computed")
		return failStep(path, e.line), s.image()
	}
	if len(commands) == 0 || bad {
		s.unsupported(e.line, path, "plugin or option step, replace it with commands")
		fs := failStep(path, e.line)
		fs.If = st.If
		return fs, image
	}
	script := strings.Join(commands, "\n")
	if strings.Contains(script, "${{") {
		s.unsupported(e.line, path, "text that looks like an expression")
		return failStep(path, e.line), image
	}
	if s.matrix != nil {
		script = s.matrixText(script)
	}
	if m := ciVarRe.FindStringSubmatch(script); m != nil {
		s.partial(e.line, path, m[1]+" is not set here, use the pipeline variables instead")
	}
	st.Run = "set -e\n" + script
	s.mapped(e.line, path, "")
	return st, image
}

// matrixText rewrites ${NAME} for each matrix variable.
func (s *stepCI) matrixText(t string) string {
	for name := range s.matrix.Vars {
		t = strings.ReplaceAll(t, "${"+name+"}", "${{ matrix."+name+" }}")
	}
	return t
}

// ciEnv converts an environment block. A from_secret entry becomes a secret reference.
func (s *stepCI) ciEnv(p pair, path string) map[string]string {
	out := map[string]string{}
	for _, e := range pairs(p.val) {
		name := path + ".environment." + e.key
		if !identRe.MatchString(e.key) {
			s.unsupported(e.line, name, "not a plain name")
			continue
		}
		if sec, ok := scalar(lookup(e.val, "from_secret")); ok && sec != "" {
			sn := strings.ToUpper(sec)
			out[e.key] = "${{ secrets." + sn + " }}"
			s.secret(sn)
			s.mapped(e.line, name, "secret "+sn)
			continue
		}
		v, ok := scalar(e.val)
		switch {
		case !ok || strings.Contains(v, "${{"):
			s.unsupported(e.line, name, "not a plain value")
		default:
			if sv, done := s.envValue(e.line, name, e.key, v); done {
				out[e.key] = sv
			} else {
				out[e.key] = v
				s.mapped(e.line, name, "")
			}
		}
	}
	return out
}

// stepCondition converts a step's when block into an if expression. Anything
// it cannot express disables the step, so work is never run more often.
func (s *stepCI) stepCondition(p pair, path string) string {
	name := path + ".when"
	maps := []*yaml.Node{p.val}
	if p.val.Kind == yaml.SequenceNode {
		maps = p.val.Content
	}
	var alts []string
	statuses := map[string]bool{}
	for _, m := range maps {
		var clauses []string
		for _, f := range pairs(m) {
			list, ok := scalars(f.val)
			var parts []string
			switch {
			case f.key == "status" && ok:
				for _, v := range list {
					statuses[v] = true
				}
				continue
			case f.key == "event" && ok:
				for _, v := range list {
					t, known := ciEventName[v]
					if !known {
						ok = false
					}
					parts = append(parts, "trigger == '"+t+"'")
				}
			case f.key == "branch" && ok:
				for _, v := range list {
					parts = append(parts, globCond("branch", v, &ok))
				}
			case f.key == "ref" && ok:
				for _, v := range list {
					parts = append(parts, globCond("ref", v, &ok))
				}
			default:
				ok = false
			}
			if !ok || len(parts) == 0 {
				s.unsupported(f.line, name+"."+f.key, "condition not converted, the step is disabled with if: false")
				return "false"
			}
			clauses = append(clauses, "("+strings.Join(parts, " || ")+")")
		}
		if len(clauses) > 0 {
			alts = append(alts, "("+strings.Join(clauses, " && ")+")")
		}
	}
	fn := "success()"
	switch {
	case statuses["failure"] && (statuses["success"] || len(statuses) > 1):
		fn = "always()"
	case statuses["failure"]:
		fn = "failure()"
	}
	s.mapped(p.line, name, "")
	if len(alts) == 0 {
		return fn
	}
	return fn + " && (" + strings.Join(alts, " || ") + ")"
}

// globCond turns an exact name or a trailing * pattern into a comparison.
func globCond(field, v string, ok *bool) string {
	if strings.ContainsAny(v, "'\\") || strings.ContainsAny(strings.TrimSuffix(v, "*"), "*?[{") {
		*ok = false
		return ""
	}
	if pre, found := strings.CutSuffix(v, "*"); found {
		return "startsWith(" + field + ", '" + pre + "')"
	}
	return field + " == '" + v + "'"
}
