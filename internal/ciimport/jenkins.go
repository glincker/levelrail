package ciimport

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
)

func discoverJenkins(dir string) ([]string, error) {
	// ref: 7f05b768045c
	return listFiles(dir, func(n string) bool {
		return n == "Jenkinsfile" || strings.HasSuffix(strings.ToLower(n), ".jenkinsfile")
	})
}

var (
	gstringRe     = regexp.MustCompile(`\\\$|\$\{([^}]*)\}|\$\{`)
	jenkinsVarRe  = regexp.MustCompile(`\b(BUILD_NUMBER|BUILD_ID|BUILD_URL|BUILD_TAG|JOB_NAME|BRANCH_NAME|CHANGE_ID|GIT_COMMIT|GIT_BRANCH|WORKSPACE|JENKINS_URL)\b`)
	timeUnits     = map[string]time.Duration{"SECONDS": time.Second, "MINUTES": time.Minute, "HOURS": time.Hour, "DAYS": 24 * time.Hour}
	secretNameBad = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

type jenkinsConv struct {
	*conv
	def  *pipeline.Definition
	used map[string]bool
}

func convertJenkins(data []byte, c *conv) *pipeline.Definition {
	top, err := parseGroovy(string(data), c.opts.Limits)
	if err != nil {
		line := 1
		var se *syntaxError
		if errors.As(err, &se) {
			line, err = se.line, errors.New(se.msg)
		}
		c.unsupported(line, "file", "cannot read the file: "+err.Error())
		return nil
	}
	var root *stmt
	for i, s := range top {
		if s.name == "pipeline" && s.body && len(s.args) == 0 && root == nil {
			root = &top[i]
			continue
		}
		c.unsupported(s.line, s.name, "code outside the pipeline block is not converted")
	}
	if root == nil {
		c.unsupported(1, "scripted pipeline", "only declarative pipelines are converted, the file as a whole is not")
		return nil
	}
	j := &jenkinsConv{conv: c, used: map[string]bool{}, def: &pipeline.Definition{
		Version: pipeline.SchemaVersion, Name: slug(c.file[strings.LastIndex(c.file, "/")+1:], "pipeline"),
		Jobs: map[string]*pipeline.Job{}, On: pipeline.Triggers{Manual: &pipeline.ManualTrigger{}, API: true},
	}}
	j.partial(root.line, "triggers", "push and pull request triggers live on the Jenkins server, add them under on")
	j.pipeline(root)
	if len(j.def.Jobs) == 0 {
		c.unsupported(root.line, "stages", "no stage could be converted")
		return nil
	}
	return j.def
}

// stageCtx is what a stage inherits.
type stageCtx struct {
	image string
	cond  string
}

func (j *jenkinsConv) pipeline(root *stmt) {
	ctx := stageCtx{image: j.image()}
	var stages, post *stmt
	// pipeline level settings are read first, whatever their order in the file.
	for i, s := range root.block {
		switch s.name {
		case "agent":
			ctx.image = j.agent(s, ctx.image)
		case "environment":
			j.def.Env = j.environment(s, "environment")
		case "stages":
			stages = &root.block[i]
		case "post":
			post = &root.block[i]
		case "options":
			j.options(s)
		case "parameters":
			j.parameters(s)
		case "triggers":
			j.triggers(s)
		default:
			j.unsupported(s.line, s.name, "no equivalent for this section")
		}
	}
	if stages == nil {
		return
	}
	last := j.stages(stages.block, ctx, nil, true)
	if post != nil {
		j.postJobs(*post, ctx, last)
	}
}

func (j *jenkinsConv) addJob(name string, job *pipeline.Job) string {
	id := unique(slug(name, "stage"), j.used)
	checkout := true
	job.Checkout = &checkout
	if len(job.Steps) == 0 {
		job.Steps = []pipeline.Step{{Name: "no commands", Run: "true"}}
	}
	j.def.Jobs[id] = job
	j.def.JobOrder = append(j.def.JobOrder, id)
	return id
}

// stages converts a stage list. Sequential stages sharing an image become one
// job when merge is set, because only steps of one job share a workspace.
// It returns the jobs a following stage must wait for.
func (j *jenkinsConv) stages(list []stmt, ctx stageCtx, needs []string, merge bool) []string {
	var open *pipeline.Job
	for _, s := range list {
		if s.name != "stage" || !s.body {
			j.unsupported(s.line, s.name, "expected a stage")
			continue
		}
		title := "stage"
		if t, ok := single(stmt{args: s.args}, "name"); ok {
			title = t.text
		}
		st := j.stage(s, title, ctx)
		if st.nested != nil {
			if len(st.steps) > 0 || st.gate {
				j.unsupported(s.line, "stage "+title, "steps or input beside nested stages are not converted")
			}
			inner := ctx
			inner.image, inner.cond = st.image, st.cond
			if st.nested.name == "parallel" {
				var ends []string
				for _, branch := range st.nested.block {
					ends = append(ends, j.stages([]stmt{branch}, inner, needs, false)...)
				}
				needs = ends
				j.partial(st.nested.line, "parallel", "branches run as separate jobs, workspace files do not carry over")
			} else {
				needs = j.stages(st.nested.block, inner, needs, merge)
				j.mapped(st.nested.line, "stages", "")
			}
			open = nil
			continue
		}
		steps := st.steps
		if st.cond != "" {
			for i := range steps {
				if steps[i].If == "" {
					steps[i].If = st.cond
				}
			}
		}
		if merge && open != nil && open.Image == st.image && !st.gate {
			open.Steps = append(open.Steps, steps...)
			j.mapped(s.line, "stage "+title, "steps added to the previous job, which keeps the workspace")
			continue
		}
		job := &pipeline.Job{Name: literal(clean(title)), Image: st.image, Needs: needs, Steps: steps}
		if st.gate {
			job.Steps = append([]pipeline.Step{{Name: "approve " + literal(clean(title)), Uses: pipeline.KindApproval}}, steps...)
			job.If = st.cond
		}
		id := j.addJob(title, job)
		if len(needs) > 0 {
			j.partial(s.line, "stage "+title, "starts job "+id+", workspace files from earlier jobs do not carry over")
		} else {
			j.mapped(s.line, "stage "+title, "job "+id)
		}
		needs, open = []string{id}, job
		if st.gate {
			open = nil
		}
	}
	return needs
}

type stageParts struct {
	image  string
	cond   string
	gate   bool
	steps  []pipeline.Step
	nested *stmt
}

func (j *jenkinsConv) stage(s stmt, title string, ctx stageCtx) stageParts {
	out := stageParts{image: ctx.image, cond: ctx.cond}
	var env map[string]string
	var steps, post *stmt
	for i, f := range s.block {
		switch f.name {
		case "agent":
			out.image = j.agent(f, ctx.image)
		case "environment":
			env = j.environment(f, "stage environment")
		case "when":
			cond, ok := j.when(f)
			switch {
			case !ok:
				out.cond = "false"
				j.unsupported(f.line, "when", "condition not converted, the stage is disabled with if: false")
			case ctx.cond == "false":
			case ctx.cond != "":
				out.cond = ctx.cond + " && (" + cond + ")"
			default:
				out.cond = "success() && (" + cond + ")"
			}
			if ok {
				j.mapped(f.line, "when", "")
			}
		case "input":
			out.gate = true
			j.partial(f.line, "input", "replaced by an approval step, message and submitters are not carried over")
		case "steps":
			steps = &s.block[i]
		case "parallel", "stages":
			out.nested = &s.block[i]
		case "post":
			post = &s.block[i]
		default:
			j.unsupported(f.line, f.name, "no equivalent for this stage section in "+title)
		}
	}
	if steps != nil {
		out.steps = j.steps(steps.block)
		for i := range out.steps {
			out.steps[i].Env = mergeEnv(env, out.steps[i].Env)
		}
	}
	if post != nil {
		for _, p := range post.block {
			j.unsupported(p.line, "stage post "+p.name, "stage level post is not converted")
			out.steps = append(out.steps, failStep("stage post "+p.name, p.line))
		}
	}
	return out
}

func mergeEnv(base, over map[string]string) map[string]string {
	if len(base) == 0 {
		return over
	}
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

var postConditions = map[string]string{"always": "always()", "success": "success()", "failure": "failure()", "cancelled": "cancelled()", "aborted": "cancelled()"}

// postJobs turns each post condition into a job after the last stage.
func (j *jenkinsConv) postJobs(post stmt, ctx stageCtx, needs []string) {
	all := append([]string(nil), j.def.JobOrder...)
	if len(all) > 0 {
		needs = all
	}
	for _, p := range post.block {
		cond, ok := postConditions[p.name]
		if !ok || !p.body {
			j.unsupported(p.line, "post "+p.name, "this post condition has no equivalent")
			continue
		}
		j.addJob("post-"+p.name, &pipeline.Job{Image: ctx.image, Needs: needs, If: cond, Steps: j.steps(p.block)})
		j.partial(p.line, "post "+p.name, "runs as a separate job after all stages, without their workspace")
	}
}

func (j *jenkinsConv) agent(s stmt, current string) string {
	if !s.body {
		if len(s.args) == 1 && (s.args[0].text == "any" || s.args[0].text == "none") {
			j.partial(s.line, "agent "+s.args[0].text, "jobs run in "+current)
		} else {
			j.unsupported(s.line, "agent", "agent expression is not converted")
		}
		return current
	}
	for _, f := range s.block {
		if f.name != "docker" {
			j.unsupported(f.line, "agent "+f.name, "only docker images are converted, jobs run in "+current)
			continue
		}
		if t, ok := single(f, "image"); ok && !strings.Contains(t.text, "$") {
			current = t.text
			j.mapped(f.line, "agent docker", "")
			continue
		}
		for _, d := range f.block {
			if t, ok := single(d, "image"); d.name == "image" && ok && !strings.Contains(t.text, "$") {
				current = t.text
				j.mapped(d.line, "agent docker image", "")
			} else {
				j.unsupported(d.line, "agent docker "+d.name, "no equivalent")
			}
		}
	}
	return current
}

// str converts a string literal; script text keeps shell variables.
func (j *jenkinsConv) str(t gtok, script bool) (string, error) {
	if strings.Contains(t.text, "${{") {
		return "", errors.New("text contains an expression marker")
	}
	if !t.interp {
		return t.text, nil
	}
	var bad error
	out := gstringRe.ReplaceAllStringFunc(t.text, func(m string) string {
		if m == `\$` {
			return "$"
		}
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}"))
		if name, ok := strings.CutPrefix(inner, "params."); ok && identRe.MatchString(name) {
			return "${{ inputs." + name + " }}"
		}
		name := strings.TrimPrefix(inner, "env.")
		if script && identRe.MatchString(name) {
			return "${" + name + "}"
		}
		bad = errors.New("interpolation " + clean(m) + " has no equivalent")
		return m
	})
	if !script && bad == nil && strings.Contains(exprRe.ReplaceAllString(out, ""), "$") {
		bad = errors.New("variable interpolation outside a script has no equivalent")
	}
	return out, bad
}

func (j *jenkinsConv) environment(s stmt, section string) map[string]string {
	out := map[string]string{}
	for _, f := range s.block {
		name := section + " " + f.name
		a := f.args
		if !identRe.MatchString(f.name) || len(a) < 2 || a[0].text != "=" {
			j.unsupported(f.line, name, "not a plain assignment")
			continue
		}
		a = a[1:]
		if len(a) == 4 && a[0].text == "credentials" && a[2].kind == tokString {
			secret := strings.ToUpper(strings.Trim(secretNameBad.ReplaceAllString(a[2].text, "_"), "_"))
			if secret == "" || secret[0] >= '0' && secret[0] <= '9' {
				secret = f.name
			}
			j.secret(secret)
			out[f.name] = "${{ secrets." + secret + " }}"
			j.partial(f.line, name+" credentials", "create the secret "+secret+", username and password variants are not split")
			continue
		}
		if len(a) != 1 || a[0].kind == tokPunct || f.body {
			j.unsupported(f.line, name, "computed values are not converted")
			continue
		}
		if v, done := j.envValue(f.line, name, f.name, a[0].text); done {
			out[f.name] = v
			continue
		}
		v, err := j.str(a[0], false)
		if err != nil || a[0].kind == tokWord && !isLiteralWord(v) {
			j.unsupported(f.line, name, "computed values are not converted")
			continue
		}
		out[f.name] = v
		j.mapped(f.line, name, "")
	}
	return out
}

func isLiteralWord(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil || s == "true" || s == "false"
}
