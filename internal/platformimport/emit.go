package platformimport

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/spec"
)

// Emitted file names, stable so a migration PR diffs cleanly.
const (
	EmitStackFile     = "stack.yaml"
	EmitProjectFile   = "project.yaml"
	EmitDatabasesFile = "databases.yaml"
	EmitAppsFile      = "apps.yaml"
	EmitDomainsFile   = "domains.yaml"
	// EmitStaticSpecFile holds static sites as an app.yaml, which apply does not manage.
	EmitStaticSpecFile = "app.yaml"
	EmitSecretsFile    = "SECRETS.md"
	EmitNotesFile      = "MIGRATION.md"
)

// EmitSecret is a secret the emitted documents reference by name. The value
// is never held here.
type EmitSecret struct {
	Name string
	Hint string
}

// EmitApp is one app to write as a kind: App document.
type EmitApp struct {
	Name string
	// Project and Environment override the stack-wide ones when set.
	Project     string
	Environment string
	// Image is the prebuilt image. Empty means use EmitOptions.ImageRepo.
	Image string
	Port  int
	// PortlessOK marks a source where a service may have no port (stack files):
	// no port is assumed and the App is emitted as commented guidance.
	PortlessOK  bool
	Replicas    int
	Env         map[string]string
	Secrets     []EmitSecret
	Domains     []string
	MemoryBytes int64
	// Memory is a ready "512Mi" string and wins over MemoryBytes.
	Memory     string
	NanoCPUs   int64
	HealthPath string
	// HealthExec, when set, emits an exec probe instead of the HTTP path.
	HealthExec     []string
	HealthInterval int
	HealthTimeout  int
	HealthRetries  int
	Command        []string
	PreDeploy      string
	PostDeploy     string
	// Connections maps an env var to the emitted database it reads from.
	Connections map[string]EmitConnection
	Jobs        []EmitJob
	Processes   []Process
	// Policy lists proxy flags for the domain steps in MIGRATION.md.
	Policy DomainPolicy
	// Static, when set, emits a build.type: static service (no image, no port).
	Static *EmitStatic
	// Notes are follow-ups for MIGRATION.md that the documents cannot express.
	Notes []string
}

// EmitStatic is the static site part of an app: how it is built and the
// routing rules served with it.
type EmitStatic struct {
	Command, Publish, BaseDirectory string
	Args                            map[string]string
	Routes                          []spec.Route
	Headers                         []spec.HeaderRule
}

// EmitConnection is a { from: { database, field } } env reference.
type EmitConnection struct {
	Database string
	Field    string
}

// EmitJob is one scheduled job of an App document.
type EmitJob struct {
	Name     string
	Schedule string
	Command  []string
	// Mode is "exec" to run in the app's running container; empty means a fresh one.
	Mode     string
	Timezone string
}

// EmitDatabase is one kind: Database document.
type EmitDatabase struct {
	Name    string
	Project string
	Engine  string
	Version string
}

// EmitInput is everything an emit needs, from any source adapter.
type EmitInput struct {
	// Source names where the data came from, for the checklist header.
	Source    string
	Apps      []EmitApp
	Databases []EmitDatabase
	// Notes are source-wide follow-ups for MIGRATION.md.
	Notes []string
	// Environments are extra project environments to declare.
	Environments []SourceEnvironment
}

// EmitOptions name the stack and fill what the source does not know.
type EmitOptions struct {
	Stack       string
	Project     string
	Environment string
	// ImageRepo prefixes the image of an app that has none, as REPO/APP:latest.
	ImageRepo string
}

// EmitFile is one file of the emitted stack directory.
type EmitFile struct {
	Name    string
	Content []byte
}

type emitDoc struct {
	Version  int      `yaml:"version"`
	Kind     string   `yaml:"kind"`
	Metadata emitMeta `yaml:"metadata"`
	Spec     any      `yaml:"spec"`
	// guidance emits the document as comments: the schema needs a port, the source named none.
	guidance string
}

type emitMeta struct {
	Name string `yaml:"name"`
}

type emitStackSpec struct {
	Project     string `yaml:"project"`
	Environment string `yaml:"environment,omitempty"`
}

type emitEnvSpec struct {
	Project string `yaml:"project"`
}

type emitDBSpec struct {
	Engine  string `yaml:"engine"`
	Version string `yaml:"version,omitempty"`
	Project string `yaml:"project,omitempty"`
}

type emitAppSpec struct {
	Project     string  `yaml:"project,omitempty"`
	Environment string  `yaml:"environment,omitempty"`
	Service     emitSvc `yaml:"service"`
}

type emitSvc struct {
	Build     emitBuild              `yaml:"build"`
	Port      int                    `yaml:"port,omitempty"`
	Replicas  int                    `yaml:"replicas,omitempty"`
	Command   []string               `yaml:"command,omitempty"`
	Resources *emitResources         `yaml:"resources,omitempty"`
	Health    *emitHealth            `yaml:"health,omitempty"`
	Hooks     *emitHooks             `yaml:"hooks,omitempty"`
	Env       map[string]emitValue   `yaml:"env,omitempty"`
	Jobs      []emitJob              `yaml:"jobs,omitempty"`
	Processes map[string]emitProcess `yaml:"processes,omitempty"`
	Routes    []spec.Route           `yaml:"routes,omitempty"`
	Headers   []spec.HeaderRule      `yaml:"headers,omitempty"`
}

type emitProcess struct {
	Command  []string `yaml:"command,flow"`
	Replicas *int     `yaml:"replicas,omitempty"`
}

// ProcessCommandPlaceholder stands in for a process command the source does not report.
const ProcessCommandPlaceholder = "SET_COMMAND_FROM_PROCFILE"

const maxProcessName = 24

type emitJob struct {
	Name     string   `yaml:"name"`
	Schedule string   `yaml:"schedule"`
	Command  []string `yaml:"command,flow"`
	Mode     string   `yaml:"mode,omitempty"`
	Timezone string   `yaml:"timezone,omitempty"`
}

type emitBuild struct {
	Type          string            `yaml:"type"`
	Image         string            `yaml:"image,omitempty"`
	BaseDirectory string            `yaml:"baseDirectory,omitempty"`
	Command       string            `yaml:"command,omitempty"`
	Publish       string            `yaml:"publish,omitempty"`
	Args          map[string]string `yaml:"args,omitempty"`
}

type emitResources struct {
	Memory string  `yaml:"memory,omitempty"`
	CPU    float64 `yaml:"cpu,omitempty"`
}

type emitHealth struct {
	Readiness emitProbe `yaml:"readiness"`
}

type emitProbe struct {
	Path     string   `yaml:"path,omitempty"`
	Exec     []string `yaml:"exec,omitempty,flow"`
	Interval string   `yaml:"interval,omitempty"`
	Timeout  string   `yaml:"timeout,omitempty"`
	Failures int      `yaml:"failures,omitempty"`
}

type emitHooks struct {
	PreDeploy  string `yaml:"preDeploy,omitempty"`
	PostDeploy string `yaml:"postDeploy,omitempty"`
}

// emitValue is a literal env value, a secretRef by the same name, or a
// database reference.
type emitValue struct {
	literal   string
	secretRef string
	from      *EmitConnection
}

func (v emitValue) MarshalYAML() (any, error) {
	if v.from != nil {
		ref := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Value: "database"}, {Kind: yaml.ScalarNode, Value: v.from.Database},
			{Kind: yaml.ScalarNode, Value: "field"}, {Kind: yaml.ScalarNode, Value: v.from.Field},
		}}
		return &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "from"}, ref}}, nil
	}
	if v.secretRef != "" {
		return &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Value: "secretRef"}, {Kind: yaml.ScalarNode, Value: v.secretRef},
		}}, nil
	}
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v.literal}
	// YAML 1.1 readers turn yes, no, on and off into booleans, so quote them.
	if yaml11Bool.MatchString(v.literal) {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n, nil
}

var yaml11Bool = regexp.MustCompile(`(?i)^(y|n|yes|no|on|off|true|false|null|~)$`)

type emitDomainSpec struct {
	App string `yaml:"app"`
}

// EmitStack renders the stack directory: Stack, Project, Database, App and
// Domain documents plus SECRETS.md (names only) and MIGRATION.md. Output is
// sorted so the same input always gives the same bytes.
func EmitStack(in EmitInput, o EmitOptions) ([]EmitFile, error) {
	if o.Stack == "" || o.Project == "" {
		return nil, errors.New("an emit needs a stack name and a project name")
	}
	apps := append([]EmitApp(nil), in.Apps...)
	sort.SliceStable(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	dbs := append([]EmitDatabase(nil), in.Databases...)
	sort.SliceStable(dbs, func(i, j int) bool { return dbs[i].Name < dbs[j].Name })

	var appDocs, domainDocs, dbDocs []emitDoc
	var staticApps []EmitApp
	notes := append([]string(nil), in.Notes...)
	owner := map[string]string{}
	for i := range apps {
		a := &apps[i]
		if a.Static != nil {
			staticApps = append(staticApps, *a)
			continue
		}
		doc, secrets, err := emitAppDoc(a, o)
		if err != nil {
			return nil, err
		}
		a.Secrets = secrets
		appDocs = append(appDocs, doc)
		if doc.guidance != "" {
			notes = append(notes, fmt.Sprintf("app %s has no port in the source, it is commented out in %s until you set port or published_ports", a.Name, EmitAppsFile))
			continue
		}
		for _, h := range sortedUniqueStrings(a.Domains) {
			if prev, dup := owner[h]; dup {
				notes = append(notes, fmt.Sprintf("domain %s is claimed by %s and %s, it is emitted for %s only", h, prev, a.Name, prev))
				continue
			}
			owner[h] = a.Name
			domainDocs = append(domainDocs, emitDoc{Version: 1, Kind: "Domain", Metadata: emitMeta{Name: h}, Spec: emitDomainSpec{App: a.Name}})
		}
	}
	for _, d := range dbs {
		dbDocs = append(dbDocs, emitDoc{Version: 1, Kind: "Database", Metadata: emitMeta{Name: d.Name}, Spec: emitDBSpec{Engine: d.Engine, Version: d.Version, Project: firstNonEmpty(d.Project, o.Project)}})
	}

	head := []emitDoc{{Version: 1, Kind: "Project", Metadata: emitMeta{Name: o.Project}, Spec: map[string]string{}}}
	if o.Environment != "" {
		head = append(head, emitDoc{Version: 1, Kind: "Environment", Metadata: emitMeta{Name: o.Environment}, Spec: emitEnvSpec{Project: o.Project}})
	}
	declared := map[string]bool{o.Project: true}
	seenEnv := map[string]bool{EnvironmentKey(o.Project, o.Environment): true}
	for _, e := range in.Environments {
		if e.Project != "" && !declared[e.Project] {
			declared[e.Project] = true
			head = append(head, emitDoc{Version: 1, Kind: "Project", Metadata: emitMeta{Name: e.Project}, Spec: map[string]string{}})
		}
	}
	for _, e := range in.Environments {
		if e.Project == "" || e.Name == "" || seenEnv[EnvironmentKey(e.Project, e.Name)] {
			continue
		}
		seenEnv[EnvironmentKey(e.Project, e.Name)] = true
		head = append(head, emitDoc{Version: 1, Kind: "Environment", Metadata: emitMeta{Name: e.Name}, Spec: emitEnvSpec{Project: e.Project}})
	}
	var files []EmitFile
	for _, g := range []struct {
		name string
		docs []emitDoc
	}{
		{EmitStackFile, []emitDoc{{Version: 1, Kind: "Stack", Metadata: emitMeta{Name: o.Stack}, Spec: emitStackSpec{Project: o.Project, Environment: o.Environment}}}},
		{EmitProjectFile, head}, {EmitDatabasesFile, dbDocs}, {EmitAppsFile, appDocs}, {EmitDomainsFile, domainDocs},
	} {
		if len(g.docs) == 0 {
			continue
		}
		b, err := marshalDocs(g.docs)
		if err != nil {
			return nil, err
		}
		files = append(files, EmitFile{Name: g.name, Content: b})
	}
	if len(staticApps) > 0 {
		b, err := emitStaticSpec(staticApps)
		if err != nil {
			return nil, err
		}
		files = append(files, EmitFile{Name: EmitStaticSpecFile, Content: b})
	}
	files = append(files,
		EmitFile{Name: EmitSecretsFile, Content: []byte(renderSecrets(in.Source, o, apps, dbs))},
		EmitFile{Name: EmitNotesFile, Content: []byte(renderNotes(in.Source, o, apps, notes))})
	return files, nil
}

func emitAppDoc(a *EmitApp, o EmitOptions) (emitDoc, []EmitSecret, error) {
	image := a.Image
	if image == "" {
		if o.ImageRepo == "" {
			return emitDoc{}, nil, fmt.Errorf("app %s has no image: pass --image-repo REGISTRY/NAMESPACE so its image is named REGISTRY/NAMESPACE/%s:latest", a.Name, a.Name)
		}
		image = strings.TrimRight(o.ImageRepo, "/") + "/" + a.Name + ":latest"
	}
	if a.Port == 0 && !a.PortlessOK {
		a.Port = 80
		a.Notes = append(a.Notes, "the source names no port, 80 is assumed: set the port the image listens on")
	}
	if a.Port == 0 {
		a.Notes = append(a.Notes, "the source names no port, none is invented: set port (HTTP) or published_ports (other protocols) before applying")
	}
	guidance := ""
	if a.Port == 0 {
		guidance = "no port in the source, so this App is commented out to keep the stack valid. Uncomment it and set port (HTTP) or published_ports (other protocols), then apply."
	}
	svc := emitSvc{Build: emitBuild{Type: "image", Image: image}, Port: a.Port, Replicas: a.Replicas, Command: a.Command}
	if a.MemoryBytes > 0 || a.NanoCPUs > 0 || a.Memory != "" {
		r := &emitResources{CPU: float64(a.NanoCPUs) / 1e9, Memory: a.Memory}
		if a.MemoryBytes > 0 && a.Memory == "" {
			r.Memory = fmt.Sprintf("%dMi", (a.MemoryBytes+(1<<20)-1)>>20)
		}
		svc.Resources = r
	}
	if len(a.HealthExec) > 0 {
		p := emitProbe{Exec: a.HealthExec, Failures: a.HealthRetries}
		if a.HealthInterval > 0 {
			p.Interval = (time.Duration(a.HealthInterval) * time.Second).String()
		}
		if a.HealthTimeout > 0 {
			p.Timeout = (time.Duration(a.HealthTimeout) * time.Second).String()
		}
		svc.Health = &emitHealth{Readiness: p}
	} else if a.HealthPath != "" {
		svc.Health = &emitHealth{Readiness: emitProbe{Path: a.HealthPath}}
	}
	if a.PreDeploy != "" || a.PostDeploy != "" {
		svc.Hooks = &emitHooks{PreDeploy: a.PreDeploy, PostDeploy: a.PostDeploy}
	}
	env := map[string]emitValue{}
	secrets := map[string]string{}
	for _, s := range a.Secrets {
		if _, linked := a.Connections[s.Name]; !linked {
			secrets[s.Name] = s.Hint
		}
	}
	for k, c := range a.Connections {
		env[k] = emitValue{from: &EmitConnection{Database: c.Database, Field: c.Field}}
	}
	for k, v := range a.Env {
		if _, linked := a.Connections[k]; linked {
			continue
		}
		if envredact.SensitiveName(k) || envredact.SensitiveValue(k, v) {
			if _, ok := secrets[k]; !ok {
				secrets[k] = "looked like a secret on the source, so it is a reference here"
			}
			continue
		}
		env[k] = emitValue{literal: v}
	}
	names := make([]string, 0, len(secrets))
	for k := range secrets {
		names = append(names, k)
		env[k] = emitValue{secretRef: k}
	}
	sort.Strings(names)
	out := make([]EmitSecret, 0, len(names))
	for _, k := range names {
		out = append(out, EmitSecret{Name: k, Hint: secrets[k]})
	}
	if len(env) > 0 {
		svc.Env = env
	}
	for _, j := range a.Jobs {
		svc.Jobs = append(svc.Jobs, emitJob(j))
	}
	for _, p := range a.Processes {
		if svc.Processes == nil {
			svc.Processes = map[string]emitProcess{}
		}
		e := emitProcess{Command: []string{ProcessCommandPlaceholder}}
		if p.Command != "" {
			e.Command = []string{"sh", "-c", p.Command}
		}
		if p.Name != spec.ProcessRelease {
			e.Replicas = &p.Replicas
		}
		svc.Processes[p.Name] = e
	}
	sort.SliceStable(svc.Jobs, func(i, j int) bool { return svc.Jobs[i].Name < svc.Jobs[j].Name })
	spec := emitAppSpec{Project: firstNonEmpty(a.Project, o.Project), Environment: firstNonEmpty(a.Environment, o.Environment), Service: svc}
	return emitDoc{Version: 1, Kind: "App", Metadata: emitMeta{Name: a.Name}, Spec: spec, guidance: guidance}, out, nil
}

func marshalDocs(docs []emitDoc) ([]byte, error) {
	var buf bytes.Buffer
	for i, d := range docs {
		var one bytes.Buffer
		enc := yaml.NewEncoder(&one)
		enc.SetIndent(2)
		if err := enc.Encode(d); err != nil {
			return nil, fmt.Errorf("platformimport: encode %s %s: %w", d.Kind, d.Metadata.Name, err)
		}
		if err := enc.Close(); err != nil {
			return nil, fmt.Errorf("platformimport: encode %s %s: %w", d.Kind, d.Metadata.Name, err)
		}
		if i > 0 {
			buf.WriteString("---\n")
		}
		if d.guidance == "" {
			buf.Write(one.Bytes())
			continue
		}
		// A comment block the loader ignores: the schema needs a port the source never named.
		buf.WriteString("# " + d.guidance + "\n")
		for _, line := range strings.Split(strings.TrimRight(one.String(), "\n"), "\n") {
			buf.WriteString("# " + line + "\n")
		}
	}
	return buf.Bytes(), nil
}

func sortedUniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func renderSecrets(source string, o EmitOptions, apps []EmitApp, dbs []EmitDatabase) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Secrets checklist for stack %s\n\n", o.Stack)
	fmt.Fprintf(&b, "Source: %s. This file lists secret names only. No value was read into these files, and none belongs in this repository.\n\n", source)
	b.WriteString("Supply each value at apply time from your CI secret store, for example:\n\n")
	example := "NAME"
	for _, a := range apps {
		if len(a.Secrets) > 0 {
			example = a.Name + "/" + a.Secrets[0].Name
			break
		}
	}
	fmt.Fprintf(&b, "```bash\nlevelrail-cli stack apply %s -f . --yes --secret %s=env:MY_CI_SECRET\n```\n\n", o.Stack, example)
	b.WriteString("Use `NAME` to set a value for every app that references it, or `app/NAME` for one app.\n")
	total := 0
	for _, a := range apps {
		if len(a.Secrets) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## App %s\n\n", a.Name)
		for _, s := range a.Secrets {
			total++
			fmt.Fprintf(&b, "- [ ] `%s`", s.Name)
			if s.Hint != "" {
				fmt.Fprintf(&b, ": %s", s.Hint)
			}
			b.WriteString("\n")
		}
	}
	if total == 0 {
		b.WriteString("\nNo secret names were found.\n")
	}
	if len(dbs) > 0 {
		b.WriteString("\n## Database connections\n\n")
		b.WriteString("Apps read these databases through `from:` references in `apps.yaml`; the platform fills in each value when the container starts, so there is nothing to set here. A connection variable listed above as a secret could not be matched to one database: point it at one with `{from: {database: NAME, field: url}}`, or supply its value.\n\n")
		for _, d := range dbs {
			fmt.Fprintf(&b, "- `%s` (%s)", d.Name, d.Engine)
			if users := connectionUsers(apps, d.Name); len(users) > 0 {
				fmt.Fprintf(&b, ": %s", strings.Join(users, ", "))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func renderNotes(source string, o EmitOptions, apps []EmitApp, general []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Migration notes for stack %s\n\n", o.Stack)
	fmt.Fprintf(&b, "Generated from %s. Review the documents in a pull request, then run `levelrail-cli stack plan %s -f .` before the first apply.\n", source, o.Stack)
	b.WriteString("\n## What the files do not do\n\n")
	b.WriteString("- Apply runs prebuilt images only. An app with no image on the source is named after the `--image-repo` you gave, and nothing builds it: push that image from your CI first.\n")
	b.WriteString("- Secret values, volumes and database contents are not carried over by the documents.\n")
	for _, n := range general {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	for _, a := range apps {
		if len(a.Notes) == 0 && a.Policy.Empty() {
			continue
		}
		fmt.Fprintf(&b, "\n## App %s\n\n", a.Name)
		for _, n := range a.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
		for _, l := range policyLines(a.Policy) {
			fmt.Fprintf(&b, "- domain policy: %s\n", l)
		}
	}
	return b.String()
}

func connectionUsers(apps []EmitApp, db string) []string {
	var out []string
	for _, a := range apps {
		for _, env := range sortedKeysOf(a.Connections) {
			if a.Connections[env].Database == db {
				out = append(out, a.Name+" `"+env+"`")
			}
		}
	}
	return out
}

func sortedKeysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// policyLines names each proxy flag as a setting for every domain of the app.
// Basic auth shows the user only: the password is set fresh on the new domain.
func policyLines(p DomainPolicy) []string {
	var out []string
	if p.ForceHTTPS {
		out = append(out, "redirect to HTTPS: on")
	}
	if p.WebSocket {
		out = append(out, "websocket upgrade: on")
	}
	if p.RedirectTo != "" {
		out = append(out, "redirect to "+p.RedirectTo)
	}
	if p.BasicAuthUser != "" {
		out = append(out, "basic auth user "+p.BasicAuthUser+" (set a new password)")
	}
	return out
}

// emitStaticSpec writes the repo-level app.yaml for static sites: apply runs
// prebuilt images only, so a static build lives in the spec file instead.
func emitStaticSpec(apps []EmitApp) ([]byte, error) {
	services := map[string]emitSvc{}
	for _, a := range apps {
		st := a.Static
		services[a.Name] = emitSvc{
			Build:   emitBuild{Type: spec.BuildStatic, BaseDirectory: st.BaseDirectory, Command: st.Command, Publish: st.Publish, Args: st.Args},
			Routes:  st.Routes,
			Headers: st.Headers,
		}
	}
	return yaml.Marshal(map[string]any{"version": 1, "services": services})
}
