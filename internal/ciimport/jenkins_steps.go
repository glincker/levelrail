package ciimport

import (
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/kit/cronexpr"
)

func (j *jenkinsConv) steps(list []stmt) []pipeline.Step {
	// ref: 3b77ba1381d5
	var out []pipeline.Step
	for _, s := range list {
		out = append(out, j.step(s)...)
	}
	return out
}

func (j *jenkinsConv) refuse(s stmt, what, note string) []pipeline.Step {
	j.unsupported(s.line, what, note)
	return []pipeline.Step{failStep(what, s.line)}
}

func (j *jenkinsConv) step(s stmt) []pipeline.Step {
	switch s.name {
	case "sh":
		t, ok := single(s, "script")
		if !ok || s.body {
			return j.refuse(s, "sh", "only a plain script string is converted")
		}
		body, err := j.str(t, true)
		if err != nil {
			return j.refuse(s, "sh", err.Error())
		}
		body = strings.TrimRight(strings.TrimLeft(body, "\n"), " \t\n")
		j.shellNotes(s.line, body)
		return []pipeline.Step{{Run: body}}
	case "echo":
		t, ok := single(s, "message")
		v, err := j.str(t, false)
		if !ok || err != nil {
			return j.refuse(s, "echo", "only a literal message is converted")
		}
		j.mapped(s.line, "echo", "")
		return []pipeline.Step{{Run: "echo " + shellQuote(v)}}
	case "checkout":
		if len(s.args) == 1 && s.args[0].text == "scm" {
			j.mapped(s.line, "checkout scm", "built in checkout")
			return nil
		}
		return j.refuse(s, "checkout", "only checkout scm is converted")
	case "timeout", "retry", "dir", "withEnv":
		if s.body {
			return j.wrapper(s)
		}
	case "archiveArtifacts":
		return j.refuse(s, s.name, "list literal paths under the job's artifacts by hand")
	case "script":
		return j.refuse(s, s.name, "Groovy script blocks are not converted")
	}
	return j.refuse(s, s.name, "no equivalent for this step")
}

func (j *jenkinsConv) wrapper(s stmt) []pipeline.Step {
	args, ok := callArgs(s)
	var apply func(*pipeline.Step)
	switch s.name {
	case "timeout":
		d, valid := jenkinsDuration(args)
		ok = ok && valid
		apply = func(p *pipeline.Step) { p.Timeout = pipeline.Duration(d) }
	case "retry":
		t, found := args[""]
		n, err := strconv.Atoi(t.text)
		ok = ok && found && len(args) == 1 && err == nil && n > 0 && n <= 11
		apply = func(p *pipeline.Step) { p.Retries = max(n-1, 0) }
	case "dir":
		t, found := single(s, "path")
		ok = found && workspacePath(t.text)
		apply = func(p *pipeline.Step) {
			if p.Run != "" {
				p.Run = "cd " + shellQuote(t.text) + "\n" + p.Run
			}
		}
	case "withEnv":
		env := map[string]string{}
		ok = true
		for _, t := range s.args {
			if t.kind != tokString {
				ok = ok && strings.Contains("()[],", t.text)
				continue
			}
			k, v, found := strings.Cut(t.text, "=")
			if !found || !identRe.MatchString(k) || strings.Contains(v, "$") {
				ok = false
				continue
			}
			if ref, done := j.envValue(s.line, "withEnv "+k, k, v); done {
				v = ref
			}
			env[k] = v
		}
		apply = func(p *pipeline.Step) { p.Env = mergeEnv(env, p.Env) }
	}
	if !ok {
		return j.refuse(s, s.name, "wrapper arguments are not converted, its steps are not run")
	}
	inner := j.steps(s.block)
	for i := range inner {
		apply(&inner[i])
	}
	j.partial(s.line, s.name, "applied to each step inside the block separately")
	return inner
}

func jenkinsDuration(args map[string]gtok) (time.Duration, bool) {
	t, ok := args["time"]
	if !ok {
		t, ok = args[""]
	}
	n, err := strconv.Atoi(t.text)
	unit := time.Minute
	if u, found := args["unit"]; found {
		unit = timeUnits[u.text]
	}
	for k := range args {
		if k != "time" && k != "unit" && k != "" {
			return 0, false
		}
	}
	return time.Duration(n) * unit, ok && err == nil && n > 0 && n <= 100000 && unit > 0
}

func (j *jenkinsConv) shellNotes(line int, body string) {
	seen := map[string]bool{}
	for _, m := range jenkinsVarRe.FindAllString(body, -1) {
		if !seen[m] {
			seen[m] = true
			j.partial(line, "sh variable "+m, "this Jenkins variable is not set, see the PIPELINE_* variables")
		}
	}
	if secretText.MatchString(exprRe.ReplaceAllString(body, "")) {
		j.partial(line, "sh", "text like secrets.NAME is treated as a secret reference")
	}
	j.mapped(line, "sh", "")
}

// when converts the conditions of a when block, which must all hold.
func (j *jenkinsConv) when(s stmt) (string, bool) {
	parts, ok := j.whenList(s.block)
	return strings.Join(parts, " && "), ok && len(parts) > 0
}

func (j *jenkinsConv) whenList(list []stmt) ([]string, bool) {
	var out []string
	for _, f := range list {
		var expr string
		switch f.name {
		case "branch":
			t, ok := single(f, "pattern")
			if !ok || strings.ContainsAny(t.text, "*?$'") {
				return nil, false
			}
			expr = "branch == '" + t.text + "'"
		case "buildingTag":
			expr = "tag != ''"
		case "changeRequest":
			if len(f.args) > 2 || f.body {
				return nil, false
			}
			expr = "trigger == 'pull_request'"
		case "not", "allOf", "anyOf":
			parts, ok := j.whenList(f.block)
			if !ok || len(parts) == 0 || f.name == "not" && len(parts) != 1 {
				return nil, false
			}
			switch f.name {
			case "not":
				expr = "!(" + parts[0] + ")"
			case "allOf":
				expr = "(" + strings.Join(parts, " && ") + ")"
			default:
				expr = "(" + strings.Join(parts, " || ") + ")"
			}
		default:
			return nil, false
		}
		out = append(out, expr)
	}
	return out, true
}

func (j *jenkinsConv) options(s stmt) {
	for _, f := range s.block {
		name := "options " + f.name
		args, ok := callArgs(f)
		switch f.name {
		case "timeout":
			if d, valid := jenkinsDuration(args); ok && valid {
				j.def.Timeout = pipeline.Duration(d)
				j.mapped(f.line, name, "")
				continue
			}
		case "disableConcurrentBuilds":
			if len(args) == 0 {
				j.def.Concurrency = &pipeline.Concurrency{Group: "${{ pipeline }}"}
				j.partial(f.line, name, "runs queue in one group per pipeline, not per branch")
				continue
			}
		}
		j.unsupported(f.line, name, "no equivalent for this option")
	}
}

func (j *jenkinsConv) parameters(s stmt) {
	seen := map[string]bool{}
	for _, f := range s.block {
		name := "parameters " + f.name
		args, _ := callArgs(f)
		p := pipeline.Parameter{Name: args["name"].text, Description: literal(args["description"].text), Default: args["defaultValue"].text}
		switch f.name {
		case "string":
		case "booleanParam":
			p.Type = "boolean"
			if p.Default == "" {
				p.Default = "false"
			}
		default:
			j.unsupported(f.line, name, "this parameter type is not converted")
			continue
		}
		if !identRe.MatchString(p.Name) || p.Name[0] == '_' || seen[p.Name] {
			j.unsupported(f.line, name, "parameter needs a unique plain name")
			continue
		}
		if sensitiveName.MatchString(p.Name) && p.Default != "" {
			p.Default = ""
			j.partial(f.line, name, "looks like a credential, the default value was not copied")
		}
		seen[p.Name] = true
		j.def.Parameters = append(j.def.Parameters, p)
		j.mapped(f.line, name, "")
	}
}

func (j *jenkinsConv) triggers(s stmt) {
	for _, f := range s.block {
		name := "triggers " + f.name
		if t, ok := single(f, "spec"); ok && f.name == "cron" && cronexpr.Validate(t.text, time.UTC, time.Now()) == nil {
			j.def.On.Schedule = append(j.def.On.Schedule, t.text)
			j.mapped(f.line, name, "times are read as UTC")
			continue
		}
		j.unsupported(f.line, name, "no equivalent, the H hash syntax and polling are not supported")
	}
}
