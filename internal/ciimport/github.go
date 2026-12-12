package ciimport

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/pipeline"
)

func discoverGitHub(dir string) ([]string, error) {
	// ref: 7d5534594ebf
	if sub := filepath.Join(dir, ".github", "workflows"); isDir(sub) {
		dir = sub
	}
	return listFiles(dir, func(n string) bool { return strings.HasSuffix(n, ".yml") || strings.HasSuffix(n, ".yaml") })
}

// discoverForge reads a Gitea or Forgejo repository: its own workflow folder
// first, then .github/workflows, which both also run. The syntax is GitHub's.
func discoverForge(own ...string) func(string) ([]string, error) {
	return func(dir string) ([]string, error) {
		for _, sub := range append(append([]string(nil), own...), ".github") {
			if d := filepath.Join(dir, sub, "workflows"); isDir(d) {
				dir = d
				break
			}
		}
		return listFiles(dir, func(n string) bool { return strings.HasSuffix(n, ".yml") || strings.HasSuffix(n, ".yaml") })
	}
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func listFiles(dir string, match func(string) bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && match(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

// pair is one mapping entry with the line of its key.
type pair struct {
	key  string
	line int
	val  *yaml.Node
}

func pairs(n *yaml.Node) []pair {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []pair
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, pair{n.Content[i].Value, n.Content[i].Line, n.Content[i+1]})
	}
	return out
}

func lookup(n *yaml.Node, key string) *yaml.Node {
	for _, p := range pairs(n) {
		if p.key == key {
			return p.val
		}
	}
	return nil
}

func scalar(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	if n.Tag == "!!null" {
		return "", true
	}
	return n.Value, true
}

func scalars(n *yaml.Node) ([]string, bool) {
	if s, ok := scalar(n); ok {
		return []string{s}, true
	}
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil, false
	}
	out := make([]string, 0, len(n.Content))
	for _, c := range n.Content {
		s, ok := scalar(c)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// checkTree refuses aliases (expansion bombs) and over deep or over large documents.
func checkTree(n *yaml.Node, depth int, nodes *int, l Limits) error {
	*nodes++
	switch {
	case n.Kind == yaml.AliasNode:
		return errors.New("yaml aliases are not accepted")
	case depth > l.MaxDepth:
		return fmt.Errorf("nested deeper than %d levels", l.MaxDepth)
	case *nodes > l.MaxNodes:
		return fmt.Errorf("more than %d yaml nodes", l.MaxNodes)
	}
	for _, c := range n.Content {
		if err := checkTree(c, depth+1, nodes, l); err != nil {
			return err
		}
	}
	return nil
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

// parseRoot decodes one yaml document whose top level is a mapping, recording
// why when it cannot.
func parseRoot(data []byte, c *conv) *yaml.Node {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		line := 1
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		c.unsupported(line, "file", "invalid yaml")
		return nil
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		c.unsupported(1, "file", "more than one yaml document")
		return nil
	}
	nodes := 0
	if err := checkTree(&doc, 0, &nodes, c.opts.Limits); err != nil {
		c.unsupported(1, "file", err.Error())
		return nil
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		c.unsupported(1, "file", "not a workflow mapping")
		return nil
	}
	return doc.Content[0]
}

func convertGitHub(data []byte, c *conv) *pipeline.Definition {
	root := parseRoot(data, c)
	if root == nil {
		return nil
	}
	base := strings.TrimSuffix(filepath.Base(c.file), filepath.Ext(c.file))
	def := &pipeline.Definition{Version: pipeline.SchemaVersion, Name: slug(base, "pipeline"), Jobs: map[string]*pipeline.Job{}}
	env := scopeEnv{}
	var jobs *yaml.Node
	var defaultDir string
	for _, p := range pairs(root) {
		switch p.key {
		case "name":
			if s, ok := scalar(p.val); ok && s != "" {
				def.Name = literal(s)
				c.mapped(p.line, "name", "")
			} else {
				c.unsupported(p.line, "name", "not a string")
			}
		case "on":
			c.githubTriggers(p, def)
		case "env":
			def.Env = c.githubEnv(p, "env", env)
		case "concurrency":
			c.githubConcurrency(p, def)
		case "defaults":
			defaultDir = c.githubDefaults(p, "defaults")
		case "jobs":
			jobs = p.val
		default:
			c.unsupported(p.line, p.key, "no equivalent for this workflow key")
		}
	}
	if def.On.IsEmpty() {
		def.On.Manual = &pipeline.ManualTrigger{}
		c.partial(1, "on", "no trigger could be converted, the pipeline starts manually only")
	}
	c.githubJobs(jobs, def, env, defaultDir)
	if len(def.Jobs) == 0 {
		c.unsupported(1, "jobs", "no jobs to convert")
		return nil
	}
	return def
}

// filters reads one event's filters; ok is false when keeping the trigger would widen it.
func (c *conv) filters(ev pair, allowed ...string) (map[string][]string, bool) {
	out, ok := map[string][]string{}, true
	if s, isScalar := scalar(ev.val); isScalar && s == "" {
		return out, true
	}
	if ev.val.Kind != yaml.MappingNode {
		c.unsupported(ev.line, "on."+ev.key, "unexpected shape")
		return out, false
	}
	for _, f := range pairs(ev.val) {
		name := "on." + ev.key + "." + f.key
		list, isList := scalars(f.val)
		negated := slices.ContainsFunc(list, func(s string) bool { return strings.HasPrefix(s, "!") || strings.Contains(s, "${{") })
		if !slices.Contains(allowed, f.key) || !isList || negated {
			c.unsupported(f.line, name, "filter has no equivalent, the whole trigger is left off so it cannot run more often than before")
			ok = false
			continue
		}
		out[f.key] = list
		c.mapped(f.line, name, "")
	}
	return out, ok
}

func (c *conv) githubTriggers(on pair, def *pipeline.Definition) {
	var events []pair
	if list, ok := scalars(on.val); ok {
		for _, e := range list {
			events = append(events, pair{e, on.line, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}})
		}
	} else {
		events = pairs(on.val)
	}
	for _, ev := range events {
		name := "on." + ev.key
		switch ev.key {
		case "push":
			f, ok := c.filters(ev, "branches", "tags", "paths", "paths-ignore")
			if !ok {
				continue
			}
			if len(f["tags"]) > 0 {
				def.On.Tag = &pipeline.TagTrigger{Patterns: f["tags"]}
			}
			if len(f["tags"]) == 0 || len(f["branches"]) > 0 {
				def.On.Push = &pipeline.RefTrigger{Branches: f["branches"], Paths: f["paths"], PathsIgnore: f["paths-ignore"]}
			}
			if len(f) == 0 {
				c.partial(ev.line, name, "branch pushes only, tag pushes need on.tag")
			} else {
				c.mapped(ev.line, name, "")
			}
		case "pull_request":
			f, ok := c.filters(ev, "branches", "types", "paths", "paths-ignore")
			if !ok {
				continue
			}
			for _, t := range f["types"] {
				if !slices.Contains(pipeline.PRTypes, t) {
					c.unsupported(ev.line, name+".types", "pull request action "+t+" does not exist here, trigger left off")
					ok = false
				}
			}
			if ok {
				def.On.PullRequest = &pipeline.PRTrigger{Branches: f["branches"], Types: f["types"], Paths: f["paths"], PathsIgnore: f["paths-ignore"]}
				c.partial(ev.line, name, "pull requests from forks are blocked unless on.pull_request.forks is set")
			}
		case "merge_group":
			if f, ok := c.filters(ev, "branches"); ok {
				def.On.MergeGroup = &pipeline.MergeGroupTrigger{Branches: f["branches"]}
				c.mapped(ev.line, name, "")
			}
		case "schedule":
			if ev.val.Kind != yaml.SequenceNode {
				c.unsupported(ev.line, name, "expected a list of cron entries")
				continue
			}
			for _, item := range ev.val.Content {
				for _, p := range pairs(item) {
					if s, ok := scalar(p.val); ok && p.key == "cron" {
						def.On.Schedule = append(def.On.Schedule, s)
						c.mapped(p.line, name+".cron", "")
					} else {
						c.unsupported(p.line, name+"."+p.key, "no equivalent")
					}
				}
			}
		case "workflow_dispatch":
			def.On.Manual = &pipeline.ManualTrigger{}
			c.mapped(ev.line, name, "")
			for _, p := range pairs(ev.val) {
				if p.key != "inputs" {
					c.unsupported(p.line, name+"."+p.key, "no equivalent")
					continue
				}
				def.On.Manual.Inputs = map[string]pipeline.Input{}
				for _, in := range pairs(p.val) {
					c.githubInput(in, def.On.Manual.Inputs)
				}
			}
		default:
			c.unsupported(ev.line, name, "event has no equivalent, nothing starts the pipeline for it")
		}
	}
}

func (c *conv) githubInput(in pair, out map[string]pipeline.Input) {
	name := "on.workflow_dispatch.inputs." + in.key
	if !identRe.MatchString(in.key) {
		c.unsupported(in.line, name, "input names may only use letters, digits and underscores")
		return
	}
	var v pipeline.Input
	for _, p := range pairs(in.val) {
		s, isScalar := scalar(p.val)
		switch {
		case p.key == "description" && isScalar:
			v.Description = literal(s)
		case p.key == "default" && isScalar:
			v.Default = s
		case p.key == "required" && isScalar:
			v.Required = s == "true"
		case p.key == "type" && (s == "string" || s == "choice" || s == "boolean"):
			v.Type = s
		case p.key == "type":
			c.partial(p.line, name+".type", "treated as a string")
		case p.key == "options":
			v.Choices, _ = scalars(p.val)
		default:
			c.unsupported(p.line, name+"."+p.key, "no equivalent")
		}
	}
	if v.Default != "" && sensitiveName.MatchString(in.key) {
		v.Default = ""
		c.partial(in.line, name, "looks like a credential, the default value was not copied")
	}
	out[in.key] = v
	c.mapped(in.line, name, "")
}

// githubEnv converts an env block and records its names in scope.
func (c *conv) githubEnv(p pair, path string, scope scopeEnv) map[string]string {
	if p.val.Kind != yaml.MappingNode {
		c.unsupported(p.line, path, "computed env blocks have no equivalent")
		return nil
	}
	out := map[string]string{}
	for _, e := range pairs(p.val) {
		name := path + "." + e.key
		s, ok := scalar(e.val)
		if !ok || !identRe.MatchString(e.key) {
			c.unsupported(e.line, name, "not a plain name and value")
			continue
		}
		if v, done := c.envValue(e.line, name, e.key, s); done {
			out[e.key] = v
		} else if v, bad := c.text(s, scope, false); len(bad) > 0 {
			c.unsupported(e.line, name, "variable left out, expression has no equivalent: "+strings.Join(bad, ", "))
			continue
		} else {
			out[e.key] = v
			c.mapped(e.line, name, "")
		}
		scope[e.key] = out[e.key]
	}
	return out
}

// envValue replaces a hardcoded credential with a secret reference.
func (c *conv) envValue(line int, construct, key, value string) (string, bool) {
	if value == "" || strings.Contains(value, "${{") || !sensitiveName.MatchString(key) {
		return "", false
	}
	c.secret(key)
	c.partial(line, construct, "looks like a hardcoded credential, the value was not copied: create the secret "+key)
	return "${{ secrets." + key + " }}", true
}

func (c *conv) githubConcurrency(p pair, def *pipeline.Definition) {
	group, cancel := "", false
	if s, ok := scalar(p.val); ok {
		group = s
	}
	for _, f := range pairs(p.val) {
		s, _ := scalar(f.val)
		switch {
		case f.key == "group":
			group = s
		case f.key == "cancel-in-progress" && (s == "true" || s == "false"):
			cancel = s == "true"
		default:
			c.unsupported(f.line, "concurrency."+f.key, "no equivalent")
		}
	}
	v, bad := c.text(group, scopeEnv{}, false)
	if v == "" || len(bad) > 0 {
		c.unsupported(p.line, "concurrency", "group has no equivalent")
		return
	}
	def.Concurrency = &pipeline.Concurrency{Group: v, CancelInProgress: cancel}
	c.mapped(p.line, "concurrency", "")
}

// githubDefaults returns the default working directory.
func (c *conv) githubDefaults(p pair, path string) string {
	dir := ""
	for _, d := range pairs(p.val) {
		if d.key != "run" {
			c.unsupported(d.line, path+"."+d.key, "no equivalent")
			continue
		}
		for _, f := range pairs(d.val) {
			s, _ := scalar(f.val)
			switch {
			case f.key == "working-directory" && workspacePath(s):
				dir = s
				c.mapped(f.line, path+".run.working-directory", "")
			case f.key == "shell" && (s == "bash" || s == "sh"):
				c.partial(f.line, path+".run.shell", "scripts run in the shell of the job image")
			default:
				c.unsupported(f.line, path+".run."+f.key, "no equivalent")
			}
		}
	}
	return dir
}

func minutes(s string) (pipeline.Duration, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || n > 100000 {
		return 0, false
	}
	return pipeline.Duration(time.Duration(n) * time.Minute), true
}
