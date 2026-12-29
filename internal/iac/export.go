package iac

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ExportOptions select what to export.
type ExportOptions struct {
	Project string
	App     string
	// Database and Node each export that one resource alone.
	Database string
	Node     string
	// Settings exports only the saved, non-sensitive runtime settings.
	Settings bool
	// Proxy exports only the managed proxy integration.
	Proxy bool
	// Domain exports only the Domain document of one host, even with no settings.
	Domain string
	// Portable leaves out what another install would refuse: secrets it does not
	// hold, sign-in rules naming local people and routes to apps outside the export.
	Portable bool
	// IncludeEnvValues writes literal env values; when false every value
	// becomes a ${{ env.NAME }} placeholder.
	IncludeEnvValues bool
}

// ExportFile is one exported document.
type ExportFile struct {
	Name    string `json:"name"`
	Kind    Kind   `json:"kind"`
	Content string `json:"content"`
}

// ExportResult is the exported documents in stable order plus warnings for
// live settings the documents cannot express.
type ExportResult struct {
	Files    []ExportFile `json:"files"`
	Warnings []string     `json:"warnings,omitempty"`
}

type outDoc struct {
	Version  int     `yaml:"version"`
	Kind     Kind    `yaml:"kind"`
	Metadata outMeta `yaml:"metadata"`
	Spec     any     `yaml:"spec,omitempty"`
}

type outMeta struct {
	Name string `yaml:"name"`
}

type outBuild struct {
	Type               string   `yaml:"type"`
	Image              string   `yaml:"image,omitempty"`
	RegistryCredential string   `yaml:"registryCredential,omitempty"`
	Path               string   `yaml:"path,omitempty"`
	BaseDirectory      string   `yaml:"baseDirectory,omitempty"`
	Command            string   `yaml:"command,omitempty"`
	Publish            string   `yaml:"publish,omitempty"`
	WatchPaths         []string `yaml:"watchPaths,omitempty"`
	WatchPathsIgnore   []string `yaml:"watchPathsIgnore,omitempty"`
	// Secrets are names only.
	Args    map[string]string `yaml:"args,omitempty"`
	Secrets []string          `yaml:"secrets,omitempty"`
}

type outService struct {
	Build          outBuild               `yaml:"build"`
	Domains        []string               `yaml:"domains,omitempty"`
	Port           int                    `yaml:"port,omitempty"`
	HostPort       int                    `yaml:"host_port,omitempty"`
	PublishedPorts []spec.PublishedPort   `yaml:"published_ports,omitempty"`
	Restart        string                 `yaml:"restart,omitempty"`
	BindAddress    string                 `yaml:"bind_address,omitempty"`
	Health         *healthFields          `yaml:"health,omitempty"`
	Resources      *resourceFields        `yaml:"resources,omitempty"`
	Security       *securityFields        `yaml:"security,omitempty"`
	Env            map[string]any         `yaml:"env,omitempty"`
	Replicas       int                    `yaml:"replicas,omitempty"`
	Strategy       string                 `yaml:"strategy,omitempty"`
	Labels         map[string]string      `yaml:"labels,omitempty"`
	Hooks          *hookFields            `yaml:"hooks,omitempty"`
	Rollout        *rolloutFields         `yaml:"rollout,omitempty"`
	Files          []fileFields           `yaml:"files,omitempty"`
	Command        []string               `yaml:"command,omitempty"`
	Entrypoint     []string               `yaml:"entrypoint,omitempty"`
	Tolerations    []placement.Toleration `yaml:"tolerations,omitempty"`
	Affinity       *placement.Affinity    `yaml:"affinity,omitempty"`
	DNS            *dnsFields             `yaml:"dns,omitempty"`
	Egress         *egressFields          `yaml:"egress,omitempty"`
	Volumes        []outVolume            `yaml:"volumes,omitempty"`
}

type outVolume struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

type outAppSpec struct {
	Project     string          `yaml:"project,omitempty"`
	Environment string          `yaml:"environment,omitempty"`
	Tags        []string        `yaml:"tags,omitempty"`
	Snapshot    *snapshotFields `yaml:"preDeploySnapshot,omitempty"`
	Source      *sourceFields   `yaml:"source,omitempty"`
	Service     outService      `yaml:"service"`
}

type exporter struct {
	d     Doer
	opts  ExportOptions
	st    *State
	docs  []outDoc
	warns []string
	tags  map[string]bool
}

// Export reads live state and renders it as documents. Output is stable:
// no timestamps or generated ids, sorted keys and a fixed document order.
func Export(ctx context.Context, d Doer, opts ExportOptions) (ExportResult, error) {
	e := &exporter{d: d, opts: opts, st: newState(), tags: map[string]bool{}}
	l := loader{d: d, st: e.st}
	if err := l.base(ctx, nil); err != nil {
		return ExportResult{}, err
	}
	if opts.Project != "" {
		if _, ok := e.st.projects[opts.Project]; !ok {
			return ExportResult{}, fmt.Errorf("project %q was not found", opts.Project)
		}
	}
	if opts.Settings {
		if err := e.settings(ctx, l); err != nil {
			return ExportResult{}, err
		}
		return e.render()
	}
	if opts.Proxy {
		if err := e.proxy(ctx, l); err != nil {
			return ExportResult{}, err
		}
		return e.render()
	}
	if opts.Node != "" {
		if err := e.node(ctx, l); err != nil {
			return ExportResult{}, err
		}
		return e.render()
	}
	if opts.Database != "" {
		if _, ok := e.st.databases[opts.Database]; !ok {
			return ExportResult{}, &StatusError{Status: http.StatusNotFound, Message: fmt.Sprintf("database %q was not found", opts.Database)}
		}
		e.loadBackupTargets(ctx, l)
		e.loadDatabaseNodes(ctx, l)
		e.databases()
		return e.render()
	}
	if opts.Domain != "" {
		return e.oneDomain(ctx)
	}
	if err := e.projects(ctx, l); err != nil {
		return ExportResult{}, err
	}
	apps, err := e.selectApps(ctx)
	if err != nil {
		return ExportResult{}, err
	}
	for _, a := range apps {
		if err := e.domainDocs(ctx, a); err != nil {
			return ExportResult{}, err
		}
		if err := e.app(ctx, l, a); err != nil {
			return ExportResult{}, err
		}
	}
	e.loadBackupTargets(ctx, l)
	e.loadDatabaseNodes(ctx, l)
	e.databases()
	e.drainDocs(ctx, l, apps)
	if opts.App == "" {
		if err := e.notificationChannels(ctx, l); err != nil {
			return ExportResult{}, err
		}
	}
	if opts.App == "" && opts.Project == "" {
		if err := e.backupTargetDocs(ctx, l); err != nil {
			return ExportResult{}, err
		}
		if err := e.dnsZoneDocs(ctx, l); err != nil {
			return ExportResult{}, err
		}
		if err := e.monitorDocs(ctx, l); err != nil {
			return ExportResult{}, err
		}
		if err := e.sinkDocs(ctx, l); err != nil {
			return ExportResult{}, err
		}
		// Unattached tags have no app to carry them, so a full export reads them from live state.
		for name := range e.st.tags {
			if !strings.HasPrefix(name, tagManagedPre) {
				e.tags[name] = true
			}
		}
		e.omitted(ctx, l)
	}
	for _, t := range sortedKeys(e.tags) {
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindTag, Metadata: outMeta{Name: t}})
	}
	return e.render()
}

func (e *exporter) projects(ctx context.Context, l loader) error {
	if e.opts.App != "" {
		return nil
	}
	for _, name := range sortedKeys(e.st.projects) {
		if e.opts.Project != "" && name != e.opts.Project {
			continue
		}
		p := e.st.projects[name]
		var env map[string]string
		if err := l.get(ctx, "/api/v1/projects/"+esc(p.ID)+"/env", &env); err != nil && !IsDenied(err) {
			return fmt.Errorf("read env of project %s: %w", name, err)
		}
		pd := outDoc{Version: SchemaVersion, Kind: KindProject, Metadata: outMeta{Name: name}}
		if m := e.envSpec(env); m != nil {
			pd.Spec = m
		}
		e.docs = append(e.docs, pd)
		var envs []wireEnvironment
		if err := l.get(ctx, "/api/v1/projects/"+esc(p.ID)+"/environments", &envs); err != nil && !IsDenied(err) {
			return fmt.Errorf("list environments of %s: %w", name, err)
		}
		for _, en := range envs {
			e.st.envs[envKey(name, en.Name)] = en
			e.st.envsByID[en.ID] = en
			var eenv map[string]string
			if err := l.get(ctx, "/api/v1/environments/"+esc(en.ID)+"/env", &eenv); err != nil && !IsDenied(err) {
				return fmt.Errorf("read env of environment %s/%s: %w", name, en.Name, err)
			}
			spec := map[string]any{"project": name}
			if en.Protected {
				spec["protected"] = true
			}
			if m := e.envSpec(eenv); m != nil {
				spec["env"] = m["env"]
			}
			e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindEnvironment, Metadata: outMeta{Name: en.Name}, Spec: spec})
		}
	}
	return nil
}

func (e *exporter) envSpec(env map[string]string) map[string]any {
	if len(env) == 0 {
		return nil
	}
	return map[string]any{"env": e.envValues(env)}
}

func (e *exporter) envValues(env map[string]string) map[string]any {
	out := make(map[string]any, len(env))
	for k, v := range env {
		if e.opts.IncludeEnvValues && !looksSecret(k, v) {
			out[k] = v
			continue
		}
		if e.opts.IncludeEnvValues {
			e.warns = append(e.warns, fmt.Sprintf("env %s looks like a secret and was written as a placeholder", k))
		}
		out[k] = "${{ env." + k + " }}"
	}
	return out
}

func (e *exporter) selectApps(ctx context.Context) ([]wireApp, error) {
	if e.opts.App != "" {
		var w wireApp
		if err := e.d.Do(ctx, http.MethodGet, "/api/v1/apps/"+esc(e.opts.App), nil, &w); err != nil {
			return nil, fmt.Errorf("read app %s: %w", e.opts.App, err)
		}
		return []wireApp{w}, nil
	}
	var list []wireApp
	if err := e.d.Do(ctx, http.MethodGet, "/api/v1/apps", nil, &list); err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []wireApp
	for _, a := range list {
		if e.opts.Project != "" && e.st.projectsByID[a.ProjectID].Name != e.opts.Project {
			continue
		}
		var full wireApp
		if err := e.d.Do(ctx, http.MethodGet, "/api/v1/apps/"+esc(a.Name), nil, &full); err != nil {
			if IsDenied(err) {
				continue
			}
			return nil, fmt.Errorf("read app %s: %w", a.Name, err)
		}
		out = append(out, full)
	}
	return out, nil
}

// withoutLANOpen swaps a temporary network opening for what closing it restores, so it never becomes lasting config.
func (e *exporter) withoutLANOpen(ctx context.Context, a *wireApp) error {
	if a.HostPort == nil || net.ParseIP(a.BindAddress) == nil || net.ParseIP(a.BindAddress).IsLoopback() {
		return nil
	}
	var o struct {
		Active  bool   `json:"active"`
		Address string `json:"address"`
		Restore *struct {
			BindAddress    string                `json:"bind_address"`
			HostPort       *int                  `json:"host_port"`
			PublishedPorts []store.PublishedPort `json:"published_ports"`
		} `json:"restore"`
	}
	err := e.d.Do(ctx, http.MethodGet, "/api/v1/apps/"+esc(a.Name)+"/open-network", nil, &o)
	var se *StatusError
	if IsNotFound(err) || (errors.As(err, &se) && se.Status == http.StatusNotImplemented) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read network opening of %s: %w", a.Name, err)
	}
	if o.Active && o.Restore != nil && o.Address == a.BindAddress {
		a.BindAddress, a.HostPort, a.PublishedPorts = o.Restore.BindAddress, o.Restore.HostPort, o.Restore.PublishedPorts
		if a.BindAddress == "" {
			a.BindAddress = bindaddr.Default
		}
	}
	return nil
}

func (e *exporter) app(ctx context.Context, l loader, a wireApp) error {
	if err := e.ensureEnvs(ctx, l, a.ProjectID); err != nil {
		return err
	}
	if err := e.withoutLANOpen(ctx, &a); err != nil {
		return err
	}
	f := appFromWire(a, idNames{e.st})
	svc := outService{Build: outBuild{Type: spec.BuildImage, Image: f.Image, RegistryCredential: f.RegistryCredential}, Domains: f.Domains, Port: f.Port, HostPort: f.HostPort,
		Health: f.Health, Resources: f.Resources, Security: f.Security, Labels: f.Labels, Hooks: f.Hooks, Command: f.Command, Entrypoint: a.Entrypoint, Restart: f.Restart}
	if f.PublishedPorts != nil {
		svc.PublishedPorts = *f.PublishedPorts
	}
	e.st.apps[a.Name] = &liveApp{}
	if err := l.rolloutOf(ctx, a.Name); err != nil {
		return err
	}
	svc.Rollout = e.st.apps[a.Name].rollout
	files, err := l.liveFiles(ctx, a.Name)
	if err != nil {
		return fmt.Errorf("read files of %s: %w", a.Name, err)
	}
	svc.Files = files
	source, err := e.appSource(ctx, l, a.Name, &svc.Build)
	if err != nil {
		return err
	}
	snapshot, err := e.appSnapshot(ctx, l, a.Name)
	if err != nil {
		return err
	}
	if f.Placement != nil {
		if f.Placement.Tolerations != nil {
			svc.Tolerations = *f.Placement.Tolerations
		}
		svc.Affinity = f.Placement.Affinity
	}
	if f.DNS != nil {
		svc.DNS = f.DNS
	}
	svc.Egress = f.Egress
	if f.BindAddress != bindaddr.Default {
		svc.BindAddress = f.BindAddress
	}
	if f.Replicas != spec.DefaultReplicas {
		svc.Replicas = f.Replicas
	}
	if f.Strategy != spec.StrategyBlueGreen {
		svc.Strategy = f.Strategy
	}
	for _, n := range sortedKeys(f.Volumes) {
		svc.Volumes = append(svc.Volumes, outVolume{Name: n, Path: f.Volumes[n]})
	}
	env := e.envValues(f.Env)
	for _, n := range f.SecretEnv {
		env[n] = map[string]string{"secretRef": n}
	}
	for k, ref := range f.SecretRefs {
		env[k] = secretRefDoc(ref)
	}
	for k, ref := range f.Connections {
		db, field := splitConnRef(ref)
		env[k] = map[string]map[string]string{"from": {"database": db, "field": field}}
	}
	if len(env) > 0 {
		svc.Env = env
	}
	if u := unsupportedApp(a); len(u) > 0 {
		e.warns = append(e.warns, fmt.Sprintf("app %s: %s are not exported and are kept when the export is applied", a.Name, strings.Join(u, ", ")))
	}
	if source == nil && (strings.HasPrefix(f.Image, ":") || f.Image == "" || spec.IsPendingImage(f.Image)) {
		e.warns = append(e.warns, fmt.Sprintf("app %s has no built image yet; its export cannot be applied until it does", a.Name))
	}
	var tags []string
	for _, t := range f.Tags {
		if !strings.HasPrefix(t, tagManagedPre) {
			tags = append(tags, t)
			e.tags[t] = true
		}
	}
	e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindApp, Metadata: outMeta{Name: a.Name},
		Spec: outAppSpec{Project: f.Project, Environment: f.Environment, Tags: tags, Snapshot: snapshot, Source: source, Service: svc}})
	return e.appExtras(ctx, l, a.Name)
}

func (e *exporter) ensureEnvs(ctx context.Context, l loader, projectID string) error {
	p, ok := e.st.projectsByID[projectID]
	if !ok {
		return nil
	}
	for _, en := range e.st.envs {
		if en.ProjectID == projectID {
			return nil
		}
	}
	var envs []wireEnvironment
	if err := l.fetch(ctx, "environments/"+p.Name, "list environments of "+p.Name, "/api/v1/projects/"+esc(projectID)+"/environments", &envs); err != nil {
		return err
	}
	for _, en := range envs {
		e.st.envs[envKey(p.Name, en.Name)] = en
		e.st.envsByID[en.ID] = en
	}
	return nil
}

func (e *exporter) appExtras(ctx context.Context, l loader, name string) error {
	e.st.apps[name] = &liveApp{}
	if err := l.lb(ctx, name); err != nil {
		return err
	}
	if lb := e.st.lbs[name]; lb.Configured {
		var cfg loadbalancer.Config
		if err := remarshal(lb.Config, &cfg); err == nil {
			e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindLoadBalancer, Metadata: outMeta{Name: name}, Spec: cfg})
		}
	}
	if err := l.pipelinesOf(ctx, name); err != nil {
		return err
	}
	for _, pn := range sortedKeys(e.st.pipelines[name]) {
		p := e.st.pipelines[name][pn]
		if p.Source == "repo" {
			continue
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindPipeline, Metadata: outMeta{Name: pn},
			Spec: map[string]any{"app": name, "yaml": strings.TrimRight(p.YAML, "\n") + "\n", "enabled": p.Enabled}})
	}
	if len(e.st.channels) == 0 {
		if err := l.channels(ctx); err != nil {
			return err
		}
	}
	if err := l.alertsOf(ctx, name); err != nil {
		return err
	}
	for _, an := range sortedKeys(e.st.alerts[name]) {
		f := alertFromWire(e.st, e.st.alerts[name][an])
		f["app"] = name
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindAlertRule, Metadata: outMeta{Name: an}, Spec: f})
	}
	return e.cronJobs(ctx, l, name)
}

func (e *exporter) cronJobs(ctx context.Context, l loader, app string) error {
	if err := l.jobsOf(ctx, app); err != nil {
		return err
	}
	for _, jn := range sortedKeys(e.st.liveJobs(app)) {
		j := e.st.liveJobs(app)[jn]
		if j.Source == jobSourceSpec {
			continue
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindCronJob, Metadata: outMeta{Name: jn}, Spec: cronSpecOut(app, jobFromWire(j))})
	}
	return nil
}

func (e *exporter) databases() {
	if e.opts.App != "" {
		return
	}
	for _, name := range sortedKeys(e.st.databases) {
		if e.opts.Database != "" && name != e.opts.Database {
			continue
		}
		db := e.st.databases[name]
		project := e.st.projectsByID[db.ProjectID].Name
		if e.opts.Project != "" && project != e.opts.Project {
			continue
		}
		s := map[string]any{"engine": db.Engine}
		putIf(s, "version", db.Version)
		putIf(s, "project", project)
		if node := e.st.nodeNames[db.NodeID]; node != "" {
			s["placement"] = map[string]any{"node": node}
		}
		if db.Pooler {
			pm := map[string]any{"enabled": true}
			if db.PoolSize > 0 {
				pm["pool_size"] = db.PoolSize
			}
			if db.MaxConn > 0 {
				pm["max_client_conn"] = db.MaxConn
			}
			s["pooler"] = pm
		}
		if target := e.backupTargetName(db.BackupTargetID); target != "" && db.BackupSchedule != "" {
			bm := map[string]any{"target": target, "schedule": db.BackupSchedule}
			if db.BackupRetain > 0 {
				bm["retain"] = db.BackupRetain
			}
			if db.BackupRetainDays > 0 {
				bm["retain_days"] = db.BackupRetainDays
			}
			s["backup"] = bm
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindDatabase, Metadata: outMeta{Name: name}, Spec: s})
	}
}

// node writes the one Node document, or 404 when no node has that name.
func (e *exporter) node(ctx context.Context, l loader) error {
	var all []wireNode
	if err := l.fetch(ctx, "nodes", "list nodes", "/api/v1/nodes", &all); err != nil {
		return err
	}
	var ids []string
	for _, n := range all {
		if n.Name == e.opts.Node {
			ids = append(ids, n.ID)
		}
	}
	switch len(ids) {
	case 0:
		return &StatusError{Status: http.StatusNotFound, Message: fmt.Sprintf("node %q was not found", e.opts.Node)}
	case 1:
	default:
		return &StatusError{Status: http.StatusConflict, Message: fmt.Sprintf("more than one node is named %q", e.opts.Node)}
	}
	base := "/api/v1/nodes/" + esc(ids[0])
	var lb struct {
		Labels map[string]string `json:"labels"`
	}
	if err := l.fetch(ctx, "node", "read labels of node "+e.opts.Node, base+"/labels", &lb); err != nil {
		return err
	}
	var tb struct {
		Taints []placement.Taint `json:"taints"`
	}
	if err := l.fetch(ctx, "node", "read taints of node "+e.opts.Node, base+"/taints", &tb); err != nil {
		return err
	}
	taints := make([]map[string]string, 0, len(tb.Taints))
	for _, t := range tb.Taints {
		m := map[string]string{"key": t.Key, "effect": string(t.Effect)}
		if t.Value != "" {
			m["value"] = t.Value
		}
		taints = append(taints, m)
	}
	labels := lb.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindNode, Metadata: outMeta{Name: e.opts.Node},
		Spec: map[string]any{"labels": labels, "taints": taints}})
	return nil
}

// settings writes one Setting document per saved row. Values still coming
// from env or the default are left out so the file only pins what an operator chose.
func (e *exporter) settings(ctx context.Context, l loader) error {
	var list struct {
		Settings []liveSetting `json:"settings"`
	}
	if err := l.fetch(ctx, "settings", "list runtime settings", "/api/v1/settings/runtime", &list); err != nil {
		return err
	}
	sort.Slice(list.Settings, func(i, j int) bool { return list.Settings[i].Key < list.Settings[j].Key })
	for _, s := range list.Settings {
		if s.Source != runtimesettings.SourceSaved {
			continue
		}
		if def, ok := settingDefinition(s.Key); !ok || def.Sensitive || s.Sensitive {
			e.warns = append(e.warns, fmt.Sprintf("setting %s holds a credential or is unknown and was skipped", s.Key))
			continue
		}
		if s.Key == runtimesettings.KeyLANOpenAllowUnrestricted && string(s.Value) != "false" {
			e.warns = append(e.warns, fmt.Sprintf("setting %s cannot be turned on from files and was skipped", s.Key))
			continue
		}
		v, err := settingExportValue(s.Value)
		if err != nil {
			e.warns = append(e.warns, fmt.Sprintf("setting %s has a value that cannot be exported and was skipped", s.Key))
			continue
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindSetting, Metadata: outMeta{Name: s.Key}, Spec: map[string]any{"value": v}})
	}
	return nil
}

// settingExportValue keeps integers as integers, since a float64 would render
// large numbers in exponent form and fail the next validation.
func settingExportValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i, nil
		}
		return n.Float64()
	}
	return v, nil
}

func (e *exporter) render() (ExportResult, error) {
	sort.SliceStable(e.docs, func(i, j int) bool {
		if ri, rj := kindRank(e.docs[i].Kind), kindRank(e.docs[j].Kind); ri != rj {
			return ri < rj
		}
		return docSortKey(e.docs[i]) < docSortKey(e.docs[j])
	})
	res := ExportResult{Warnings: sortedUnique(e.warns)}
	for _, doc := range e.docs {
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(doc); err != nil {
			return ExportResult{}, fmt.Errorf("encode %s %s: %w", doc.Kind, doc.Metadata.Name, err)
		}
		if err := enc.Close(); err != nil {
			return ExportResult{}, fmt.Errorf("encode %s %s: %w", doc.Kind, doc.Metadata.Name, err)
		}
		res.Files = append(res.Files, ExportFile{Name: fileName(doc), Kind: doc.Kind, Content: buf.String()})
	}
	return res, nil
}

func docSortKey(d outDoc) string {
	if m, ok := d.Spec.(map[string]any); ok {
		if a, ok := m["app"].(string); ok {
			return a + "/" + d.Metadata.Name
		}
		if p, ok := m["project"].(string); ok {
			return p + "/" + d.Metadata.Name
		}
	}
	return d.Metadata.Name
}

func fileName(d outDoc) string {
	name := strings.ToLower(string(d.Kind)) + "-" + d.Metadata.Name
	if m, ok := d.Spec.(map[string]any); ok {
		if a, ok := m["app"].(string); ok {
			name = strings.ToLower(string(d.Kind)) + "-" + a + "-" + d.Metadata.Name
		} else if p, ok := m["project"].(string); ok && d.Kind == KindEnvironment {
			name = "environment-" + p + "-" + d.Metadata.Name
		}
	}
	return name + ".yaml"
}

// Join concatenates exported files into one multi-document stream.
func (r ExportResult) Join() string {
	var b strings.Builder
	for i, f := range r.Files {
		if i > 0 {
			b.WriteString("---\n")
		}
		b.WriteString(f.Content)
	}
	return b.String()
}
