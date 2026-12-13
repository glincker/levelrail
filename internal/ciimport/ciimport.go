// Package ciimport converts other CI systems' pipeline files into pipeline
// definitions. It only reads text: nothing from the input is ever executed.
package ciimport

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/pipeline"
)

// DefaultImage is the job image used when the source names a hosted runner.
const DefaultImage = "ubuntu:24.04"

// Limits bound what one import reads and walks.
type Limits struct {
	MaxBytes int
	MaxDepth int
	MaxNodes int
	MaxFiles int
}

// DefaultLimits are used for any limit left at zero.
var DefaultLimits = Limits{MaxBytes: 512 << 10, MaxDepth: 40, MaxNodes: 20000, MaxFiles: 100}

// LimitsFromEnv reads APP_CI_IMPORT_MAX_* overrides.
func LimitsFromEnv(lookup func(string) (string, bool)) Limits {
	// ref: 67556c1fff7d
	l := DefaultLimits
	for name, dst := range map[string]*int{
		"APP_CI_IMPORT_MAX_BYTES": &l.MaxBytes, "APP_CI_IMPORT_MAX_DEPTH": &l.MaxDepth,
		"APP_CI_IMPORT_MAX_NODES": &l.MaxNodes, "APP_CI_IMPORT_MAX_FILES": &l.MaxFiles,
	} {
		if v, ok := lookup(name); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				*dst = n
			}
		}
	}
	return l
}

// Options tune a conversion.
type Options struct {
	Limits Limits
	// Image replaces DefaultImage.
	Image string
}

// File is one converted pipeline.
type File struct {
	Name string
	Data []byte
}

// Result is the converted pipelines and the account of every construct.
type Result struct {
	Files  []File
	Report Report
	// Failed counts inputs that produced no pipeline.
	Failed int
}

// source is one CI system. Adding a provider means adding one entry to sources.
type source struct {
	// discover lists the input files of a directory.
	discover func(dir string) ([]string, error)
	// convert returns nil when nothing usable can be produced; it must then
	// have recorded why.
	convert func(data []byte, c *conv) *pipeline.Definition
}

var sources = map[string]source{
	"github":     {discover: discoverGitHub, convert: convertGitHub},
	"gitea":      {discover: discoverForge(".gitea"), convert: convertGitHub},
	"forgejo":    {discover: discoverForge(".forgejo", ".gitea"), convert: convertGitHub},
	"jenkins":    {discover: discoverJenkins, convert: convertJenkins},
	"woodpecker": {discover: discoverWoodpecker, convert: convertWoodpecker},
	"gitlab":     {discover: discoverGitLab, convert: convertGitLab},
	"drone":      {discover: discoverDrone, convert: convertDrone},
}

// Sources lists the supported source names.
func Sources() []string {
	out := make([]string, 0, len(sources))
	for k := range sources {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// conv is the state of converting one file.
type conv struct {
	file string
	opts Options
	rep  *Report
}

func (c *conv) row(s Status, line int, construct, note string) {
	c.rep.Rows = append(c.rep.Rows, Row{File: c.file, Line: max(line, 1), Construct: clean(construct), Status: s, Note: clean(note)})
}
func (c *conv) mapped(line int, construct, note string)  { c.row(StatusMapped, line, construct, note) }
func (c *conv) partial(line int, construct, note string) { c.row(StatusPartial, line, construct, note) }
func (c *conv) unsupported(line int, construct, note string) {
	c.row(StatusUnsupported, line, construct, note)
}

func (c *conv) secret(name string) {
	if !slices.Contains(c.rep.Secrets, name) {
		c.rep.Secrets = append(c.rep.Secrets, name)
		sort.Strings(c.rep.Secrets)
	}
}

func (c *conv) image() string {
	if c.opts.Image != "" {
		return c.opts.Image
	}
	return DefaultImage
}

// Import converts a file, or every pipeline file under a directory.
func Import(name, path string, opts Options) (*Result, error) {
	src, ok := sources[name]
	if !ok {
		return nil, fmt.Errorf("unknown source %q (use %s)", name, strings.Join(Sources(), " or "))
	}
	def := DefaultLimits
	for _, p := range []struct{ v, d *int }{
		{&opts.Limits.MaxBytes, &def.MaxBytes}, {&opts.Limits.MaxDepth, &def.MaxDepth},
		{&opts.Limits.MaxNodes, &def.MaxNodes}, {&opts.Limits.MaxFiles, &def.MaxFiles},
	} {
		if *p.v <= 0 {
			*p.v = *p.d
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	paths := []string{path}
	if st.IsDir() {
		if paths, err = src.discover(path); err != nil {
			return nil, err
		}
		if len(paths) == 0 {
			return nil, fmt.Errorf("no %s pipeline files under %s", name, path)
		}
	}
	if len(paths) > opts.Limits.MaxFiles {
		return nil, fmt.Errorf("%d files exceed the limit of %d", len(paths), opts.Limits.MaxFiles)
	}
	res := &Result{Report: Report{Source: name, Rows: []Row{}, Secrets: []string{}}}
	used := map[string]bool{}
	for _, p := range paths {
		c := &conv{file: filepath.ToSlash(p), opts: opts, rep: &res.Report}
		data, err := readCapped(p, st.IsDir(), opts.Limits.MaxBytes)
		if err != nil {
			c.unsupported(1, "file", err.Error())
			res.Failed++
			continue
		}
		d := src.convert(data, c)
		if d == nil {
			res.Failed++
			continue
		}
		out, err := render(d)
		if err != nil {
			c.unsupported(1, "file", err.Error())
			res.Failed++
			continue
		}
		res.Files = append(res.Files, File{Name: outputName(p, used), Data: out})
		c.lintRows(out)
	}
	return res, nil
}

// readCapped refuses links found by discovery, so a directory cannot pull in outside files.
func readCapped(p string, discovered bool, limit int) ([]byte, error) {
	stat := os.Stat
	if discovered {
		stat = os.Lstat
	}
	st, err := stat(p)
	if err != nil {
		return nil, errors.New("cannot read the file")
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if st.Size() > int64(limit) {
		return nil, fmt.Errorf("larger than the %d byte limit", limit)
	}
	data, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil, errors.New("cannot read the file")
	}
	if len(data) > limit {
		return nil, fmt.Errorf("larger than the %d byte limit", limit)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("not a text file")
	}
	return data, nil
}

func render(d *pipeline.Definition) ([]byte, error) {
	var doc yaml.Node
	if err := doc.Encode(d); err != nil {
		return nil, errors.New("cannot encode the converted pipeline")
	}
	orderJobs(&doc, d.JobOrder)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, errors.New("cannot encode the converted pipeline")
	}
	if err := enc.Close(); err != nil {
		return nil, errors.New("cannot encode the converted pipeline")
	}
	if _, issues := pipeline.Validate(buf.Bytes()); len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, i := range issues {
			msgs = append(msgs, i.Path+": "+i.Message)
		}
		return nil, fmt.Errorf("the converted pipeline is not valid: %s", strings.Join(msgs, "; "))
	}
	return buf.Bytes(), nil
}

// orderJobs keeps jobs in source order instead of the encoder's sorted order.
func orderJobs(doc *yaml.Node, order []string) {
	jobs := lookup(doc, "jobs")
	if jobs == nil {
		return
	}
	byName := map[string][]*yaml.Node{}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		byName[jobs.Content[i].Value] = jobs.Content[i : i+2 : i+2]
	}
	out := make([]*yaml.Node, 0, len(jobs.Content))
	for _, name := range order {
		out = append(out, byName[name]...)
		delete(byName, name)
	}
	if len(out) == len(jobs.Content) {
		jobs.Content = out
	}
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s, fallback string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = strings.TrimSuffix(fallback+"-"+s, "-")
	}
	return s[:min(len(s), 60)]
}

func unique(base string, used map[string]bool) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	used[name] = true
	return name
}

func outputName(p string, used map[string]bool) string {
	base := filepath.Base(p)
	if ext := filepath.Ext(base); ext == ".yml" || ext == ".yaml" {
		base = strings.TrimSuffix(base, ext)
	}
	return unique(slug(base, "pipeline"), used) + ".yaml"
}

// failStep stands in for something that was not converted, so a run can never
// pass while silently skipping work. It carries no input text in its script.
func failStep(what string, line int) pipeline.Step {
	return pipeline.Step{
		Name: fmt.Sprintf("not converted: %s (line %d)", literal(clean(what)), line),
		Run:  "echo 'this step was not converted, see the import report' >&2\nexit 1",
	}
}

// literal defuses expression markers in text copied as a label.
func literal(s string) string { return strings.ReplaceAll(s, "${{", "$ {{") }

var sensitiveName = regexp.MustCompile(`(?i)(token|secret|passw(or)?d|passwd|api_?key|private_?key|access_?key|credential)`)

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// workspacePath reports whether p can be used as a literal workspace path.
func workspacePath(p string) bool {
	return p != "" && !strings.ContainsAny(p, "*?[\n\r$") && !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~") &&
		filepath.IsLocal(p) && filepath.Clean(p) != "."
}

// lintRows adds one row per lint finding on the converted file, so the report
// says where a converted pipeline still needs attention.
func (c *conv) lintRows(out []byte) {
	_, issues := pipeline.Lint(out)
	for _, i := range issues {
		note := i.Message + " (" + i.Rule + ")"
		if i.Severity == pipeline.SeverityWarning {
			c.partial(max(i.Line, 1), "lint "+i.Path, note)
		} else {
			c.unsupported(max(i.Line, 1), "lint "+i.Path, note)
		}
	}
}
