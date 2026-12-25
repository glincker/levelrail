package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Edit operation names accepted by ApplyEdits.
const (
	OpAddJob       = "add_job"
	OpRemoveJob    = "remove_job"
	OpRenameJob    = "rename_job"
	OpAddNeed      = "add_need"
	OpRemoveNeed   = "remove_need"
	OpSetStage     = "set_stage"
	OpAddStep      = "add_step"
	OpRemoveStep   = "remove_step"
	OpMoveStep     = "move_step"
	OpSetPlacement = "set_placement"
)

// MaxEditOps bounds one edit request, since every op re-reads the whole file.
const MaxEditOps = 50

const (
	newJobImage = "alpine:3.20"
	newJobRun   = `echo "replace with your command"`
)

var jobKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// EditOp is one structural change to a pipeline file. Step indexes are zero
// based and count the steps as written, before templates expand.
type EditOp struct {
	Op    string   `json:"op"`
	Job   string   `json:"job"`
	To    string   `json:"to,omitempty"`
	Need  string   `json:"need,omitempty"`
	Needs []string `json:"needs,omitempty"`
	Stage string   `json:"stage,omitempty"`
	// Node and RunsOn are the server or node labels of set_placement; both empty clears them.
	Node   string            `json:"node,omitempty"`
	RunsOn []string          `json:"runs_on,omitempty"`
	Uses   string            `json:"uses,omitempty"`
	Run    string            `json:"run,omitempty"`
	With   map[string]string `json:"with,omitempty"`
	Index  int               `json:"index,omitempty"`
	Dest   int               `json:"dest,omitempty"`
}

// ApplyEdits applies ops to a pipeline file, rewriting only the lines each op
// touches so comments, order and layout survive, then validates the result.
func ApplyEdits(data []byte, ops []EditOp) ([]byte, error) {
	// ref: 821df5cb8cd4
	if len(ops) > MaxEditOps {
		return nil, fmt.Errorf("too many edits in one request (at most %d)", MaxEditOps)
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for _, op := range ops {
		doc, err := readEditDoc(lines)
		if err != nil {
			return nil, err
		}
		if lines, err = doc.apply(op); err != nil {
			return nil, err
		}
	}
	out := data
	if len(ops) > 0 {
		out = []byte(strings.Join(lines, eol))
	}
	if _, issues := Validate(out); len(issues) > 0 {
		return nil, errors.New(issues[0].String())
	}
	return out, nil
}

// SourceSteps lists each job's steps as written, so step indexes match EditOp.
func SourceSteps(data []byte) map[string][]string {
	var raw struct {
		Jobs map[string]struct {
			Steps []Step `yaml:"steps"`
		} `yaml:"jobs"`
	}
	out := map[string][]string{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return out
	}
	for key, job := range raw.Jobs {
		names := []string{}
		for _, s := range job.Steps {
			names = append(names, s.DisplayName())
		}
		out[key] = names
	}
	return out
}

type editDoc struct {
	lines []string
	root  *yaml.Node
	jobs  *yaml.Node
}

func readEditDoc(lines []string) (*editDoc, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines, "\n")), &doc); err != nil {
		return nil, fmt.Errorf("invalid yaml: %w", err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the yaml root must be a mapping")
	}
	root := doc.Content[0]
	jobs := mapValue(root, "jobs")
	if jobs == nil || !isBlock(jobs, yaml.MappingNode) {
		return nil, errors.New("jobs must be an indented block to edit it here, change it in the YAML")
	}
	return &editDoc{lines: lines, root: root, jobs: jobs}, nil
}

func isBlock(n *yaml.Node, kind yaml.Kind) bool {
	return n.Kind == kind && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0
}

func (d *editDoc) job(key string) (*yaml.Node, *yaml.Node, error) {
	i := mapIndex(d.jobs, key)
	if i < 0 {
		return nil, nil, fmt.Errorf("unknown job %q", key)
	}
	k, v := d.jobs.Content[i], d.jobs.Content[i+1]
	if !isBlock(v, yaml.MappingNode) {
		return nil, nil, fmt.Errorf("job %q is written inline or shared, change it in the YAML", key)
	}
	return k, v, nil
}

func (d *editDoc) apply(op EditOp) ([]string, error) {
	if op.Op == OpAddJob {
		return d.addJob(op)
	}
	key, job, err := d.job(op.Job)
	if err != nil {
		return nil, err
	}
	switch op.Op {
	case OpRemoveJob:
		return d.removeJob(op.Job)
	case OpRenameJob:
		return d.renameJob(key, op)
	case OpAddNeed:
		return d.addNeed(job, op)
	case OpRemoveNeed:
		if !slices.Contains(needsOf(job), op.Need) {
			return nil, fmt.Errorf("job %q does not need %q", op.Job, op.Need)
		}
		return d.dropNeed(job, op.Need)
	case OpSetStage:
		var value *yaml.Node
		if op.Stage != "" {
			value = strNode(op.Stage)
		}
		return d.setField(job, "stage", value)
	case OpSetPlacement:
		return d.setPlacement(job, op)
	case OpAddStep:
		return d.addStep(job, op)
	case OpRemoveStep, OpMoveStep:
		return d.changeSteps(job, op)
	}
	return nil, fmt.Errorf("unknown edit %q", op.Op)
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// blockEnd returns the line after the last one belonging to the entry that
// starts at start; dashes allows sequence items level with their key.
func blockEnd(lines []string, start, indent int, dashes bool) int {
	end := start + 1
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		in := indentOf(lines[i])
		if in > indent || (dashes && in == indent && strings.HasPrefix(t, "-")) {
			end = i + 1
			continue
		}
		if strings.HasPrefix(t, "#") {
			continue
		}
		break
	}
	return end
}

// headStart moves start up over the comment lines written above an entry.
func headStart(lines []string, start, indent int) int {
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "#") && indentOf(lines[start-1]) == indent {
		start--
	}
	return start
}

// entry is the line range of a mapping key and everything under it.
func (d *editDoc) entry(name *yaml.Node) (int, int) {
	start, indent := name.Line-1, name.Column-1
	return headStart(d.lines, start, indent), blockEnd(d.lines, start, indent, true)
}

func (d *editDoc) items(seq *yaml.Node) [][2]int {
	out := make([][2]int, 0, len(seq.Content))
	for _, item := range seq.Content {
		start := item.Line - 1
		for start > 0 && !strings.HasPrefix(strings.TrimSpace(d.lines[start]), "-") {
			start--
		}
		indent := indentOf(d.lines[start])
		out = append(out, [2]int{headStart(d.lines, start, indent), blockEnd(d.lines, start, indent, false)})
	}
	return out
}

func splice(lines []string, start, end int, with []string) []string {
	out := append([]string{}, lines[:start]...)
	out = append(out, with...)
	return append(out, lines[end:]...)
}

// cut removes a range and the blank line that would otherwise double up.
func cut(lines []string, start, end int) []string {
	out := splice(lines, start, end, nil)
	if start > 0 && strings.TrimSpace(out[start-1]) == "" && (start >= len(out) || strings.TrimSpace(out[start]) == "") {
		out = splice(out, start-1, start, nil)
	}
	return out
}

func strNode(v string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(v)
	return n
}

func mapNode(pairs ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: pairs}
}

func seqNode(style yaml.Style, items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: style, Content: items}
}

func flowList(values []string) *yaml.Node {
	n := seqNode(yaml.FlowStyle)
	for _, v := range values {
		n.Content = append(n.Content, strNode(v))
	}
	return n
}

// render encodes a node as lines indented by pad spaces.
func render(n *yaml.Node, step, pad int) ([]string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(step)
	if err := enc.Encode(n); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	out := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	for i := range out {
		if out[i] != "" {
			out[i] = strings.Repeat(" ", pad) + out[i]
		}
	}
	return out, nil
}

func stepNode(op EditOp) (*yaml.Node, error) {
	if (op.Run == "") == (op.Uses == "") {
		return nil, errors.New("a step sets either run or uses")
	}
	n := mapNode(strNode("run"), strNode(op.Run))
	if op.Uses != "" {
		n = mapNode(strNode("uses"), strNode(op.Uses))
	}
	if len(op.With) > 0 {
		var with yaml.Node
		if err := with.Encode(op.With); err != nil {
			return nil, fmt.Errorf("encode with: %w", err)
		}
		n.Content = append(n.Content, strNode("with"), &with)
	}
	return n, nil
}

func (d *editDoc) addJob(op EditOp) ([]string, error) {
	if !jobKeyRe.MatchString(op.Job) {
		return nil, fmt.Errorf("job name %q must start with a letter and use letters, digits, dash or underscore", op.Job)
	}
	if mapIndex(d.jobs, op.Job) >= 0 {
		return nil, fmt.Errorf("a job named %q already exists", op.Job)
	}
	for _, n := range op.Needs {
		if mapIndex(d.jobs, n) < 0 {
			return nil, fmt.Errorf("needs unknown job %q", n)
		}
	}
	job := mapNode()
	stage := op.Stage
	if v := mapValue(d.root, "version"); stage == "" && v != nil && v.Value == fmt.Sprint(StageGraphVersion) {
		if s := mapValue(d.root, "stages"); s != nil && len(s.Content) > 0 {
			stage = s.Content[len(s.Content)-1].Value
		}
	}
	if stage != "" {
		job.Content = append(job.Content, strNode("stage"), strNode(stage))
	}
	if len(op.Needs) > 0 {
		job.Content = append(job.Content, strNode("needs"), flowList(op.Needs))
	}
	step := EditOp{Run: op.Run, Uses: op.Uses, With: op.With}
	if step.Run == "" && step.Uses == "" {
		step.Run = newJobRun
	}
	node, err := stepNode(step)
	if err != nil {
		return nil, err
	}
	if step.Run != "" {
		job.Content = append(job.Content, strNode("image"), strNode(newJobImage))
	}
	job.Content = append(job.Content, strNode("steps"), seqNode(0, node))

	first, firstBody := d.jobs.Content[0], d.jobs.Content[1]
	indent, width := first.Column-1, 2
	if isBlock(firstBody, yaml.MappingNode) {
		width = firstBody.Content[0].Column - 1 - indent
	}
	add, err := render(mapNode(strNode(op.Job), job), width, indent)
	if err != nil {
		return nil, err
	}
	start, end := d.entry(d.jobs.Content[len(d.jobs.Content)-2])
	if len(d.jobs.Content) > 2 && strings.TrimSpace(d.lines[start-1]) == "" {
		add = append([]string{""}, add...)
	}
	return splice(d.lines, end, end, add), nil
}

func (d *editDoc) removeJob(name string) ([]string, error) {
	if len(d.jobs.Content) <= 2 {
		return nil, errors.New("a pipeline needs at least one job")
	}
	// References go first, re-reading each time so line numbers stay true.
	doc := d
	for i := 0; i+1 < len(doc.jobs.Content); i += 2 {
		job := doc.jobs.Content[i+1]
		if job.Kind != yaml.MappingNode || !slices.Contains(needsOf(job), name) {
			continue
		}
		if !isBlock(job, yaml.MappingNode) {
			return nil, fmt.Errorf("job %q is written inline, change it in the YAML", doc.jobs.Content[i].Value)
		}
		lines, err := doc.dropNeed(job, name)
		if err != nil {
			return nil, err
		}
		if doc, err = readEditDoc(lines); err != nil {
			return nil, err
		}
	}
	start, end := doc.entry(doc.jobs.Content[mapIndex(doc.jobs, name)])
	return cut(doc.lines, start, end), nil
}

func needsNodes(job *yaml.Node) []*yaml.Node {
	v := mapValue(job, "needs")
	switch {
	case v == nil:
		return nil
	case v.Kind == yaml.SequenceNode:
		return v.Content
	case v.Kind == yaml.ScalarNode && v.Value != "":
		return []*yaml.Node{v}
	}
	return nil
}

func needsOf(job *yaml.Node) []string {
	var out []string
	for _, n := range needsNodes(job) {
		out = append(out, n.Value)
	}
	return out
}

// replaceScalar rewrites one scalar in place, keeping its quoting.
func replaceScalar(lines []string, n *yaml.Node, value string) {
	line := []rune(lines[n.Line-1])
	start := n.Column - 1
	if start < len(line) && (line[start] == '"' || line[start] == '\'') {
		start++
	}
	end := min(start+len([]rune(n.Value)), len(line))
	lines[n.Line-1] = string(line[:start]) + value + string(line[end:])
}

func (d *editDoc) renameJob(key *yaml.Node, op EditOp) ([]string, error) {
	if !jobKeyRe.MatchString(op.To) {
		return nil, fmt.Errorf("job name %q must start with a letter and use letters, digits, dash or underscore", op.To)
	}
	if mapIndex(d.jobs, op.To) >= 0 {
		return nil, fmt.Errorf("a job named %q already exists", op.To)
	}
	refs := []*yaml.Node{key}
	for i := 1; i < len(d.jobs.Content); i += 2 {
		for _, n := range needsNodes(d.jobs.Content[i]) {
			if n.Value == op.Job {
				refs = append(refs, n)
			}
		}
	}
	// Right to left, so earlier columns on a shared line stay valid.
	slices.SortFunc(refs, func(a, b *yaml.Node) int { return b.Column - a.Column })
	lines := slices.Clone(d.lines)
	for _, n := range refs {
		replaceScalar(lines, n, op.To)
	}
	return lines, nil
}

func (d *editDoc) dependsOn(from, target string, seen map[string]bool) bool {
	if from == target {
		return true
	}
	job := mapValue(d.jobs, from)
	if seen[from] || job == nil {
		return false
	}
	seen[from] = true
	return slices.ContainsFunc(needsOf(job), func(n string) bool { return d.dependsOn(n, target, seen) })
}

func (d *editDoc) addNeed(job *yaml.Node, op EditOp) ([]string, error) {
	switch {
	case mapIndex(d.jobs, op.Need) < 0:
		return nil, fmt.Errorf("unknown job %q", op.Need)
	case op.Need == op.Job:
		return nil, errors.New("a job cannot need itself")
	case slices.Contains(needsOf(job), op.Need):
		return nil, fmt.Errorf("job %q already needs %q", op.Job, op.Need)
	case d.dependsOn(op.Need, op.Job, map[string]bool{}):
		return nil, fmt.Errorf("%q already waits for %q, so this would create a dependency cycle", op.Need, op.Job)
	}
	cur := mapValue(job, "needs")
	if cur != nil && isBlock(cur, yaml.SequenceNode) {
		ranges := d.items(cur)
		last := ranges[len(ranges)-1]
		add, err := render(seqNode(0, strNode(op.Need)), 2, cur.Column-1)
		if err != nil {
			return nil, err
		}
		return splice(d.lines, last[1], last[1], add), nil
	}
	return d.setField(job, "needs", flowList(append(needsOf(job), op.Need)))
}

// dropNeed removes one entry of a job's needs, and the key once it is empty.
func (d *editDoc) dropNeed(job *yaml.Node, need string) ([]string, error) {
	cur := mapValue(job, "needs")
	rest := slices.DeleteFunc(needsOf(job), func(n string) bool { return n == need })
	if len(rest) > 0 && isBlock(cur, yaml.SequenceNode) {
		i := slices.IndexFunc(cur.Content, func(n *yaml.Node) bool { return n.Value == need })
		r := d.items(cur)[i]
		return splice(d.lines, r[0], r[1], nil), nil
	}
	var value *yaml.Node
	if len(rest) > 0 {
		value = flowList(rest)
	}
	return d.setField(job, "needs", value)
}

// setField replaces, inserts or (with a nil value) removes one key of a job.
func (d *editDoc) setField(job *yaml.Node, field string, value *yaml.Node) ([]string, error) {
	indent := job.Content[0].Column - 1
	i := mapIndex(job, field)
	var start, end int
	if i >= 0 {
		line, old := job.Content[i].Line-1, job.Content[i+1]
		start, end = line, blockEnd(d.lines, line, indent, true)
		if value == nil {
			// The first key may carry the comment that describes the whole job.
			if i > 0 {
				start = headStart(d.lines, start, indent)
			}
			return splice(d.lines, start, end, nil), nil
		}
		value.LineComment = old.LineComment
	} else {
		if value == nil {
			return d.lines, nil
		}
		start = headStart(d.lines, job.Content[0].Line-1, indent)
		if s := mapIndex(job, "stage"); field == "needs" && s >= 0 {
			start = blockEnd(d.lines, job.Content[s].Line-1, indent, true)
		}
		end = start
	}
	add, err := render(mapNode(strNode(field), value), 2, indent)
	if err != nil {
		return nil, err
	}
	return splice(d.lines, start, end, add), nil
}

// setPlacement writes node or runs_on and drops the other, since a job with node ignores runs_on.
func (d *editDoc) setPlacement(job *yaml.Node, op EditOp) ([]string, error) {
	if op.Node != "" && len(op.RunsOn) > 0 {
		return nil, errors.New("set either node or runs_on, not both")
	}
	var node, labels *yaml.Node
	if op.Node != "" {
		node = strNode(op.Node)
	}
	if len(op.RunsOn) > 0 {
		labels = flowList(op.RunsOn)
	}
	lines, err := d.setField(job, "node", node)
	if err != nil {
		return nil, err
	}
	// Read again so line numbers stay true after the first change.
	next, err := readEditDoc(lines)
	if err != nil {
		return nil, err
	}
	if _, job, err = next.job(op.Job); err != nil {
		return nil, err
	}
	return next.setField(job, "runs_on", labels)
}

func (d *editDoc) steps(job *yaml.Node, name string) (*yaml.Node, error) {
	steps := mapValue(job, "steps")
	if steps == nil || !isBlock(steps, yaml.SequenceNode) {
		return nil, fmt.Errorf("the steps of job %q are not an indented list, change them in the YAML", name)
	}
	return steps, nil
}

func (d *editDoc) addStep(job *yaml.Node, op EditOp) ([]string, error) {
	steps, err := d.steps(job, op.Job)
	if err != nil {
		return nil, err
	}
	node, err := stepNode(op)
	if err != nil {
		return nil, err
	}
	ranges := d.items(steps)
	end := ranges[len(ranges)-1][1]
	add, err := render(seqNode(0, node), 2, steps.Column-1)
	if err != nil {
		return nil, err
	}
	return splice(d.lines, end, end, add), nil
}

func (d *editDoc) changeSteps(job *yaml.Node, op EditOp) ([]string, error) {
	steps, err := d.steps(job, op.Job)
	if err != nil {
		return nil, err
	}
	n := len(steps.Content)
	if op.Index < 0 || op.Index >= n || (op.Op == OpMoveStep && (op.Dest < 0 || op.Dest >= n)) {
		return nil, fmt.Errorf("job %q has no step at that position", op.Job)
	}
	ranges := d.items(steps)
	if op.Op == OpRemoveStep {
		if n == 1 {
			return nil, fmt.Errorf("job %q needs at least one step", op.Job)
		}
		return cut(d.lines, ranges[op.Index][0], ranges[op.Index][1]), nil
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	order = slices.Delete(order, op.Index, op.Index+1)
	order = slices.Insert(order, op.Dest, op.Index)
	var moved []string
	for slot, from := range order {
		if slot > 0 {
			moved = append(moved, d.lines[ranges[slot-1][1]:ranges[slot][0]]...)
		}
		moved = append(moved, d.lines[ranges[from][0]:ranges[from][1]]...)
	}
	return splice(d.lines, ranges[0][0], ranges[n-1][1], moved), nil
}
