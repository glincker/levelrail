package iac

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/spec"
)

// Options carry apply-time inputs that never live in a resource file.
type Options struct {
	// Vars resolve ${{ env.NAME }} placeholders.
	Vars map[string]string
	// Source names this apply source; apps it creates carry a managed-by
	// tag and only those are ever pruned.
	Source string
	// Secrets maps "NAME" or "app/NAME" to a value to store at apply time.
	// Values never appear in a plan, result or export.
	Secrets map[string]string
	// Project limits prune to managed apps of this project, matching the
	// project filter applied to the files.
	Project string
	// BelowRoot is set by a caller whose token is under the root tier; job
	// writes then fail the plan instead of stopping partway.
	BelowRoot bool
	// Prune deletes managed resources absent from the files.
	Prune bool
	// NoDeploy skips the restart that applies an env change to a running app.
	NoDeploy bool
	// ContinueOnError keeps applying after an item fails.
	ContinueOnError bool
	// Cloud is the approved cloud plan; without it every cloud write is refused.
	Cloud *CloudApproval
	// Attachments holds referenced compose files by cleaned relative path.
	Attachments map[string][]byte
	// ComposeEnvApplied maps a compose App to the env digest its stack last
	// applied, since a compose revision never stores env values.
	ComposeEnvApplied map[string]string
	// ConfirmDestroy is set server side when the caller typed the stack name;
	// a prune never removes a compose App without it.
	ConfirmDestroy bool
	// AppPolicy, when set, judges each App create or image change against deploy policies.
	AppPolicy AppPolicyFunc
	// CanWriteApp reports whether the applying caller may change an app. Nil means
	// unknown: such a plan is display only and apply refuses path rules to other apps.
	CanWriteApp func(app string) bool
	// SourceAccess checks the caller before a repository is connected to an app.
	// Nil leaves it to the API, which checks every write with the caller's own rights.
	SourceAccess SourceAccessFunc
	// SnapshotAccess is the same check for the pre-deploy snapshot policy.
	SnapshotAccess func(target AppTarget) error
	// CIGate checks that waitForCI can work before a source is saved with it.
	CIGate CIGateFunc
}

// maxEnvironmentNameLen mirrors the API limit on environment names.
const maxEnvironmentNameLen = 64

var (
	appNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	envKeyRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type issueSink struct {
	d      *Document
	issues []Issue
}

func (s *issueSink) atCode(code, path, format string, args ...any) {
	s.at(path, format, args...)
	s.issues[len(s.issues)-1].Code = code
}

func (s *issueSink) at(path, format string, args ...any) {
	s.issues = append(s.issues, Issue{File: s.d.File, Path: path, Line: lineFor(s.d.Root, strings.Split(path, ".")), Message: fmt.Sprintf(format, args...)})
}

// Build validates every document (schema first, then semantics) and turns
// them into canonical resources. It returns no resources when any issue
// exists, so nothing is planned from a partly valid input.
func Build(docs []*Document, opts Options) ([]*Resource, []Issue) {
	var issues []Issue
	if lim := composeLimits(); lim.Enabled && len(opts.Attachments) > 0 {
		issues = append(issues, checkComposeAttachments(opts.Attachments, lim)...)
	}
	docs = append([]*Document(nil), docs...)
	for i, d := range docs {
		if d.Root == nil || d.Root.Kind != yaml.MappingNode {
			continue
		}
		// Before the schema pass so a bad name is reported alongside other issues.
		ns := &issueSink{d: d}
		checkResourceName(d, ns)
		issues = append(issues, ns.issues...)
		if isCloudKind(d.Kind) && !cloudEnabled() {
			issues = append(issues, cloudDisabledIssue(d))
			continue
		}
		var subst map[string][]string
		if d.Kind == KindApp {
			var mi []Issue
			d, subst, mi = substituteAppFields(d, opts)
			docs[i] = d
			issues = append(issues, mi...)
		}
		si, err := schemaIssues(d)
		if err != nil {
			issues = append(issues, Issue{File: d.File, Line: d.Line, Message: err.Error()})
			continue
		}
		issues = append(issues, hideSubstituted(si, subst)...)
	}
	if len(issues) > 0 {
		return nil, sortIssues(issues)
	}

	var out []*Resource
	for _, d := range docs {
		sink := &issueSink{d: d}
		r := buildOne(d, opts, sink)
		checkPlaceholders(r, sink)
		if r != nil && len(sink.issues) == 0 {
			if w := betaWarning(r.Kind); w != "" {
				r.Warnings = append(r.Warnings, w)
			}
			out = append(out, r)
		}
		issues = append(issues, sink.issues...)
	}
	issues = append(issues, crossChecks(out)...)
	if len(issues) > 0 {
		return nil, sortIssues(issues)
	}
	return out, nil
}

// checkPlaceholders rejects a ${{ ... }} left in a rendered field, so a typo or
// an unsupported spot never reaches a live app as a literal string.
func checkPlaceholders(r *Resource, s *issueSink) {
	if r == nil || r.Kind == KindPipeline {
		return
	}
	keys := make([]string, 0, len(r.Fields))
	for k := range r.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if m := findPlaceholder(r.Fields[k]); m != "" {
			s.at("spec", "field %q still holds the unresolved placeholder %q; ${{ env.NAME }} is replaced from a var flag and ${{ secrets.NAME }} only works as a whole env var value", k, m)
		}
	}
}

var anyPlaceRe = regexp.MustCompile(`\$\{\{.*?\}\}`)

func findPlaceholder(v any) string {
	switch t := v.(type) {
	case string:
		return anyPlaceRe.FindString(t)
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if m := findPlaceholder(t[k]); m != "" {
				return m
			}
		}
	case map[string]string:
		for _, e := range t {
			if m := anyPlaceRe.FindString(e); m != "" {
				return m
			}
		}
	case []any:
		for _, e := range t {
			if m := findPlaceholder(e); m != "" {
				return m
			}
		}
	}
	return ""
}

func sortIssues(in []Issue) []Issue {
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].File != in[j].File {
			return in[i].File < in[j].File
		}
		return in[i].Line < in[j].Line
	})
	return in
}

// checkResourceName applies the API's own name rules at build time, so a
// document the API would refuse at creation never reaches a plan.
func checkResourceName(d *Document, s *issueSink) {
	switch d.Kind {
	case KindApp, KindDatabase:
		if err := spec.ValidateServiceName(d.Name); err != nil {
			s.atCode(CodeInvalidName, "metadata.name", "%s", err.Error())
		}
	case KindEnvironment:
		if len(d.Name) > maxEnvironmentNameLen {
			s.atCode(CodeInvalidName, "metadata.name", "name must be at most %d characters", maxEnvironmentNameLen)
		}
	}
}

func buildOne(d *Document, opts Options, s *issueSink) *Resource {
	r := &Resource{Kind: d.Kind, Name: d.Name, Doc: d}
	switch d.Kind {
	case KindProject:
		r.Fields = map[string]any{}
		if env := specEnv(d, s, opts); len(env) > 0 {
			r.Fields["env"] = env
		}
	case KindEnvironment:
		var sp struct {
			Project   string `yaml:"project"`
			Protected bool   `yaml:"protected"`
		}
		decodeSpec(d, &sp, s)
		r.Scope = sp.Project
		r.Fields = map[string]any{}
		if sp.Protected {
			r.Fields["protected"] = true
		}
		if env := specEnv(d, s, opts); len(env) > 0 {
			r.Fields["env"] = env
		}
	case KindTag:
		if len(d.Name) > 64 {
			s.at("metadata.name", "tag names are at most 64 characters")
		}
		r.Fields = map[string]any{}
	case KindCloudAccount, KindCloudNetwork, KindCloudInstance, KindCloudBucket:
		r.Fields = buildCloud(d, s)
		// Only warn while no planner is installed; otherwise the items are planned for real.
		if !CloudPlannerInstalled() {
			r.Warnings = append(r.Warnings, cloudValidateOnlyWarning)
		}
	case KindNode:
		r.Fields = buildNode(d, s)
	case KindConnectionProfile:
		r.Fields = buildConnectionProfile(d, s)
	case KindNotificationChannel:
		buildNotificationChannel(d, r, s)
	case KindMonitor:
		buildMonitor(d, r, s)
	case KindLogDrain:
		buildLogDrain(d, r, s)
	case KindExportDestination:
		buildExportDestination(d, r, s)
	case KindBackupTarget:
		buildBackupTarget(d, r, s)
	case KindDNSZone:
		buildDNSZone(d, r, s)
	case KindSetting:
		r.Fields = buildSetting(d, s)
	case KindDatabase:
		var sp struct {
			Engine  string `yaml:"engine"`
			Version string `yaml:"version"`
			Project string `yaml:"project"`
			Pooler  *struct {
				Enabled       bool `yaml:"enabled"`
				PoolSize      int  `yaml:"pool_size"`
				MaxClientConn int  `yaml:"max_client_conn"`
			} `yaml:"pooler"`
			Backup    *databaseBackup `yaml:"backup"`
			Placement *struct {
				Node string `yaml:"node"`
			} `yaml:"placement"`
		}
		decodeSpec(d, &sp, s)
		r.Fields = map[string]any{"engine": sp.Engine}
		putIf(r.Fields, "version", sp.Version)
		putIf(r.Fields, "project", sp.Project)
		if sp.Pooler != nil {
			if sp.Pooler.Enabled && sp.Engine != "postgres" {
				s.at("spec.pooler", "the connection pooler is only supported for postgres")
			}
			r.Fields["pooler"] = sp.Pooler.Enabled
			if sp.Pooler.PoolSize < 0 || sp.Pooler.MaxClientConn < 0 {
				s.at("spec.pooler", "pool_size and max_client_conn must be positive")
			}
			if sp.Pooler.PoolSize > 0 {
				r.Fields["pooler_pool_size"] = sp.Pooler.PoolSize
			}
			if sp.Pooler.MaxClientConn > 0 {
				r.Fields["pooler_max_client_conn"] = sp.Pooler.MaxClientConn
			}
		}
		if sp.Backup != nil {
			r.Fields["backup"] = buildDatabaseBackup(sp.Backup, s)
		}
		if sp.Placement != nil {
			r.Fields["placement"] = map[string]any{"node": sp.Placement.Node}
		}
	case KindApp:
		return buildApp(d, opts, s)
	case KindDomain:
		buildDomain(d, r, s, opts)
	case KindLoadBalancer:
		var cfg loadbalancer.Config
		decodeSpec(d, &cfg, s)
		if err := cfg.Validate(); err != nil {
			s.at("spec", "%v", err)
		}
		r.Fields = toMap(cfg.Defaults())
	case KindPipeline:
		return buildPipeline(d, s)
	case KindAlertRule:
		return buildAlert(d, s)
	case KindCronJob:
		return buildCron(d, s)
	case KindProxyIntegration:
		r.Fields = buildProxyIntegration(d, s)
	}
	return r
}

func putIf(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func decodeSpec(d *Document, out any, s *issueSink) {
	if d.SpecNode == nil {
		return
	}
	if err := d.SpecNode.Decode(out); err != nil {
		s.at("spec", "%v", err)
	}
}

func specEnv(d *Document, s *issueSink, opts Options) map[string]string {
	envNode := mapValue(d.SpecNode, "env")
	if envNode == nil {
		return nil
	}
	out := map[string]string{}
	for i := 0; i+1 < len(envNode.Content); i += 2 {
		k, vn := envNode.Content[i].Value, envNode.Content[i+1]
		v, ok := resolveLiteral(k, vn.Value, "spec.env."+k, s, opts)
		if ok {
			out[k] = v
		}
	}
	return out
}

// resolveLiteral substitutes variables and refuses literals that look like
// secrets. Values that arrive through a variable are the caller's call.
func resolveLiteral(key, raw, path string, s *issueSink, opts Options) (string, bool) {
	if secretPlaceRe.MatchString(raw) {
		s.at(path, "a secret reference is only valid on an app env var, not here")
		return "", false
	}
	val, missing := substituteVars(raw, opts.Vars)
	for _, m := range missing {
		s.at(path, "variable %s is not provided (pass it with a var flag)", m)
	}
	if len(missing) > 0 {
		return "", false
	}
	if val == raw && looksSecret(key, raw) {
		s.at(path, "%s looks like a secret; documents never hold secret values, use a secretRef and set the value with the secret flag or the secrets API", key)
		return "", false
	}
	return val, true
}

func crossChecks(rs []*Resource) []Issue {
	seen := map[string]*Resource{}
	var issues []Issue
	domainOwner := map[string]string{}
	for _, r := range rs {
		if prev, dup := seen[r.Key()]; dup {
			issues = append(issues, Issue{File: r.Doc.File, Line: r.Doc.Line, Message: fmt.Sprintf("%s is declared twice (first at %s:%d)", r.Key(), prev.Doc.File, prev.Doc.Line)})
			continue
		}
		seen[r.Key()] = r
		hosts := stringList(r.Fields["domains"])
		if r.Kind == KindDomain {
			hosts = []string{r.Name}
		}
		for _, h := range hosts {
			app, _ := r.Fields["app"].(string)
			if r.Kind == KindApp {
				app = r.Name
			}
			if prev, ok := domainOwner[h]; ok && prev != app {
				issues = append(issues, Issue{File: r.Doc.File, Line: r.Doc.Line, Message: fmt.Sprintf("domain %s is claimed by both %s and %s", h, prev, app)})
			}
			domainOwner[h] = app
		}
	}
	return issues
}

func buildPipeline(d *Document, s *issueSink) *Resource {
	var sp struct {
		App     string `yaml:"app"`
		YAML    string `yaml:"yaml"`
		Enabled *bool  `yaml:"enabled"`
	}
	decodeSpec(d, &sp, s)
	_, pissues := pipeline.Validate([]byte(sp.YAML))
	base := 0
	if n := mapValue(d.SpecNode, "yaml"); n != nil {
		base = n.Line
	}
	for _, pi := range pissues {
		s.issues = append(s.issues, Issue{File: d.File, Path: "spec.yaml", Line: base + pi.Line, Message: pi.Message})
	}
	enabled := true
	if sp.Enabled != nil {
		enabled = *sp.Enabled
	}
	return &Resource{Kind: KindPipeline, Name: d.Name, Scope: sp.App, Doc: d,
		Fields: map[string]any{"yaml": strings.TrimRight(sp.YAML, "\n"), "enabled": enabled}}
}

func buildAlert(d *Document, s *issueSink) *Resource {
	var sp struct {
		App                   string   `yaml:"app"`
		Type                  string   `yaml:"type"`
		Metric                string   `yaml:"metric"`
		Comparator            string   `yaml:"comparator"`
		Threshold             *float64 `yaml:"threshold"`
		For                   string   `yaml:"for"`
		RestartCountThreshold int      `yaml:"restartCountThreshold"`
		RestartWindow         string   `yaml:"restartWindow"`
		Channel               string   `yaml:"channel"`
		Enabled               *bool    `yaml:"enabled"`
	}
	decodeSpec(d, &sp, s)
	if sp.Type == "threshold" {
		switch {
		case sp.Metric == "":
			s.atCode(CodeAlertRuleInvalid, "spec.metric", "a threshold rule needs a metric")
		case sp.Comparator != ">" && sp.Comparator != "<" && sp.Comparator != ">=" && sp.Comparator != "<=":
			s.atCode(CodeAlertRuleInvalid, "spec.comparator", "comparator %q must be one of >, <, >= or <=", sp.Comparator)
		case sp.Threshold == nil:
			s.atCode(CodeAlertRuleInvalid, "spec.threshold", "a threshold rule needs a threshold value")
		}
	}
	f := map[string]any{"type": sp.Type, "enabled": sp.Enabled == nil || *sp.Enabled}
	putIf(f, "metric", sp.Metric)
	putIf(f, "comparator", sp.Comparator)
	putIf(f, "channel", sp.Channel)
	for k, v := range map[string]string{"for": sp.For, "restartWindow": sp.RestartWindow} {
		n, err := normDuration(v)
		if err != nil {
			s.at("spec."+k, "%v", err)
		}
		putIf(f, k, n)
	}
	if sp.Threshold != nil && *sp.Threshold != 0 {
		f["threshold"] = *sp.Threshold
	}
	if sp.RestartCountThreshold > 0 {
		f["restartCountThreshold"] = sp.RestartCountThreshold
	}
	return &Resource{Kind: KindAlertRule, Name: d.Name, Scope: sp.App, Doc: d, Fields: f}
}

func buildApp(d *Document, opts Options, s *issueSink) *Resource {
	var sp struct {
		Project     string          `yaml:"project"`
		Environment string          `yaml:"environment"`
		Tags        []string        `yaml:"tags"`
		Snapshot    *snapshotFields `yaml:"preDeploySnapshot"`
	}
	decodeSpec(d, &sp, s)
	srcNode := mapValue(d.SpecNode, "source")
	svcNode := mapValue(d.SpecNode, "service")
	if cn := mapValue(d.SpecNode, "compose"); cn != nil {
		if srcNode != nil || sp.Snapshot != nil {
			s.at("spec.compose", "source and preDeploySnapshot need spec.service; a compose App runs the file next to the documents")
			return nil
		}
		return buildComposeApp(d, cn, svcNode != nil, sp.Project, sp.Environment, sp.Tags, opts, s)
	}
	env, secrets, conns, existing, refs := appEnv(svcNode, s, opts)

	trimmed := *svcNode
	trimmed.Content = nil
	for i := 0; i+1 < len(svcNode.Content); i += 2 {
		if svcNode.Content[i].Value != "env" {
			trimmed.Content = append(trimmed.Content, svcNode.Content[i], svcNode.Content[i+1])
		}
	}
	substituteImage(&trimmed, s, opts)
	var svc spec.Service
	if err := trimmed.Decode(&svc); err != nil {
		s.at("spec.service", "%v", err)
		return nil
	}
	checkSupportedService(&svc, s)
	source, build := buildSource(srcNode, &svc, s, opts)
	snapshot := buildSnapshot(sp.Snapshot, s)
	egress := takeEgress(&svc, s)
	if len(s.issues) > 0 {
		return nil
	}
	// An App document holds one service, so dependsOn cannot resolve here; apply skips it with a warning.
	checked := svc
	checked.DependsOn = nil
	if err := (&spec.Spec{Version: 1, Services: map[string]spec.Service{d.Name: checked}}).Validate(); err != nil {
		s.at("spec.service", "%s", strings.TrimPrefix(err.Error(), "spec: "))
		return nil
	}

	f := appFields{Image: svc.Build.Image, RegistryCredential: svc.Build.RegistryCredential, Port: svc.Port, HostPort: svc.HostPort, BindAddress: svc.EffectiveBindAddress(),
		Replicas: svc.EffectiveReplicas(), Strategy: svc.EffectiveStrategy(), Domains: sortedUnique(svc.Domains), Env: nonEmptyMap(env),
		SecretEnv: sortedUnique(secrets), Labels: nonEmptyMap(svc.Labels), Command: svc.Command, Entrypoint: svc.Entrypoint, Project: sp.Project, Environment: sp.Environment,
		Tags: sortedUnique(sp.Tags), Connections: nonEmptyMap(conns), SecretRefs: nonEmptyMap(refs),
		Source: source, Build: build, Snapshot: snapshot}
	if opts.Source != "" {
		f.Tags = sortedUnique(append(f.Tags, tagManagedPre+opts.Source))
	}
	if svc.PublishedPorts != nil {
		ports := normPorts(svc.PublishedPorts)
		f.PublishedPorts = &ports
	}
	f.Restart, _ = spec.ParseRestartPolicy(svc.Restart)
	var err error
	f.Resources = resourcesFromSpec(svc.Resources)
	f.Security = securityFromSpec(svc.Security)
	if f.Health, err = healthFromSpec(svc.Health); err != nil {
		s.at("spec.service.health", "%v", err)
	}
	if svc.Hooks != nil && (svc.Hooks.PreDeploy != "" || svc.Hooks.PostDeploy != "") {
		f.Hooks = &hookFields{PreDeploy: svc.Hooks.PreDeploy, PostDeploy: svc.Hooks.PostDeploy}
	}
	if f.Environment != "" && f.Project == "" {
		s.at("spec.environment", "an environment needs a project")
	}
	f.Rollout = rolloutFromSpec(svc.Rollout)
	f.Placement = placementFromSpec(svc.Tolerations, svc.Affinity)
	f.DNS = dnsFromSpec(svc.DNS, s)
	f.Egress = egress
	if len(svc.Files) > 0 {
		f.Files = filesFromSpec(svc.Files)
	}
	f.Jobs = jobsFromSpec(svc.Jobs, s)
	for _, v := range svc.Volumes {
		if v.Name != "" {
			if f.Volumes == nil {
				f.Volumes = map[string]string{}
			}
			f.Volumes[v.Name] = v.Path
		}
	}
	var warnings []string
	if k := unmanagedKeys(&svc); len(k) > 0 {
		warnings = []string{ignoredFieldsPrefix + strings.Join(k, ", ")}
	}
	return &Resource{Kind: KindApp, Name: d.Name, Doc: d, Warnings: warnings, Fields: toMap(f), SecretRefs: f.SecretEnv, ExistingSecrets: sortedUnique(existing)}
}

// substituteImage resolves ${{ env.NAME }} in build.image like env values.
func substituteImage(svc *yaml.Node, s *issueSink, opts Options) {
	substituteScalar(mapValue(mapValue(svc, "build"), "image"), "spec.service.build.image", s, opts)
}

func substituteScalar(n *yaml.Node, path string, s *issueSink, opts Options) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return
	}
	val, missing := substituteVars(n.Value, opts.Vars)
	for _, m := range missing {
		s.at(path, "variable %s is not provided (pass it with a var flag)", m)
	}
	if len(missing) == 0 {
		n.Value = val
	}
}

func checkSupportedService(svc *spec.Service, s *issueSink) {
	const p = "spec.service."
	for i, v := range svc.Volumes {
		if v.Name == "" {
			s.at(fmt.Sprintf("%svolumes[%d]", p, i), "apply supports named volumes only; host paths are never declared in the files")
		}
	}
	for i, f := range svc.Files {
		if f.Secret {
			s.at(fmt.Sprintf("%sfiles[%d].secret", p, i), "secret files would hold their content in the document; set them from the dashboard or CLI instead")
		}
	}
	if len(svc.Contexts) > 0 {
		s.at(p+"contexts", "apply does not manage deploy contexts; set them with the apps contexts command or the dashboard")
	}
	if svc.Build.Target != "" {
		s.at(p+"build.target", "apply does not manage the build stage; set it in the app's build settings from the dashboard or CLI")
	}
	if svc.LoadBalancer != nil {
		s.at(p+"loadbalancer", "declare a LoadBalancer document instead")
	}
}

// unmanagedKeys are the app.yaml keys an App document accepts but apply skips; a warning, not an
// error, so documents that already sync keep working.
func unmanagedKeys(svc *spec.Service) []string {
	var out []string
	for _, k := range []struct {
		name string
		set  bool
	}{
		{"routes", len(svc.Routes) > 0}, {"headers", len(svc.Headers) > 0}, {"static", svc.Static != nil},
		{"processes", len(svc.Processes) > 0}, {"user", svc.User != ""}, {"working_dir", svc.WorkingDir != ""},
		{"runtime", svc.Runtime != nil}, {"workload", svc.Workload != ""}, {"perNode", svc.PerNode != nil},
		{"ordered", svc.Ordered != nil}, {"init", len(svc.Init) > 0}, {"sidecars", len(svc.Sidecars) > 0},
		{"budget", svc.Budget != nil}, {"autoscale", svc.Autoscale != nil}, {"images", svc.Images != nil},
		{"next", svc.Next != nil}, {"canary", svc.Canary != nil}, {"dependsOn", len(svc.DependsOn) > 0},
		{"startAfter", len(svc.StartAfter) > 0}, {"health.selfHeal", svc.Health != nil && svc.Health.SelfHeal != nil},
	} {
		if k.set {
			out = append(out, k.name)
		}
	}
	return out
}

// appEnv returns literals, stored secret names, database connections, existing secret names and secret connection references.
func appEnv(svcNode *yaml.Node, s *issueSink, opts Options) (map[string]string, []string, map[string]string, []string, map[string]string) {
	return appEnvAt(svcNode, serviceEnvPrefix, s, opts)
}

const serviceEnvPrefix = "spec.service.env."

// appEnvAt reads the env map of a node whose issue paths start with prefix.
func appEnvAt(svcNode *yaml.Node, prefix string, s *issueSink, opts Options) (map[string]string, []string, map[string]string, []string, map[string]string) {
	envNode := mapValue(svcNode, "env")
	if envNode == nil {
		return nil, nil, nil, nil, nil
	}
	literal := map[string]string{}
	conns := map[string]string{}
	refs := map[string]string{}
	var secrets, existing []string
	for i := 0; i+1 < len(envNode.Content); i += 2 {
		k, vn := envNode.Content[i].Value, envNode.Content[i+1]
		path := prefix + k
		if !envKeyRe.MatchString(k) {
			s.at(path, "env names are letters, digits and underscores, not starting with a digit")
			continue
		}
		switch vn.Kind {
		case yaml.ScalarNode:
			if secretsource.IsRef(vn.Value) {
				if ref, err := secretsource.ParseRef(vn.Value); err != nil {
					s.at(path, "invalid secret reference: %v", err)
				} else {
					refs[k] = ref.String()
				}
				continue
			}
			if m := secretPlaceRe.FindStringSubmatch(vn.Value); m != nil {
				secrets = appendSecret(secrets, k, m[1], path, s)
				continue
			}
			if v, ok := resolveLiteral(k, vn.Value, path, s, opts); ok {
				literal[k] = v
			}
		case yaml.MappingNode:
			if text, found := secretRefMapping(vn, path, s); found {
				if text != "" {
					refs[k] = text
				}
				continue
			}
			if prefix == serviceEnvPrefix {
				if ref, found := vaultRefMapping(vn, path, s); found {
					if ref != "" {
						refs[k] = ref
					}
					continue
				}
			}
			if from := mapValue(vn, "from"); from != nil {
				if ref, ok := parseFromRef(from, path+".from", s); ok {
					conns[k] = ref
				}
				continue
			}
			before := len(secrets)
			secrets = mappingEnv(k, vn, path, secrets, s)
			if len(secrets) > before && isExistingRef(vn) {
				existing = append(existing, k)
			}
		}
	}
	return literal, secrets, conns, existing, refs
}

// isExistingRef reports { secretRef, existing: true }, a pointer at a secret
// already in the store whose value apply never writes.
func isExistingRef(vn *yaml.Node) bool {
	e := mapValue(vn, "existing")
	return mapValue(vn, "secretRef") != nil && e != nil && e.Value == "true"
}

func mappingEnv(k string, vn *yaml.Node, path string, secrets []string, s *issueSink) []string {
	if ref := mapValue(vn, "secretRef"); ref != nil {
		return appendSecret(secrets, k, ref.Value, path, s)
	}
	if n := mapValue(vn, "secret"); n != nil && n.Value == "true" {
		return append(secrets, k)
	}
	if mapValue(vn, "vault") != nil {
		s.at(path, "vault references are not supported in a compose App")
	}
	return secrets
}

func appendSecret(secrets []string, key, ref, path string, s *issueSink) []string {
	if ref != key {
		s.at(path, "secretRef %q must match the env var name %q: secrets are stored per app under the env var name", ref, key)
		return secrets
	}
	return append(secrets, key)
}

// allowedPlaceholderPath reports whether ${{ env.NAME }} may be replaced at a
// dotted path under spec.service. Anything else keeps failing as unresolved.
func allowedPlaceholderPath(rel []string) bool {
	switch {
	case len(rel) == 1 && rel[0] == "replicas":
		return true
	case len(rel) >= 2 && rel[0] == "resources", len(rel) == 2 && rel[0] == "domains", len(rel) == 2 && rel[0] == "labels":
		return true
	case len(rel) == 3 && rel[0] == "tolerations" && rel[2] == "value":
		return true
	}
	return false
}

// substituteAppFields renders the placeholder allowlist on a copy of the
// document, so the schema check that follows sees the final types.
func substituteAppFields(d *Document, opts Options) (*Document, map[string][]string, []Issue) {
	cp := *d
	cp.Root = cloneNode(d.Root)
	cp.SpecNode = mapValue(cp.Root, "spec")
	svc := mapValue(cp.SpecNode, "service")
	subst := map[string][]string{}
	var issues []Issue
	var walk func(n *yaml.Node, rel []string)
	walk = func(n *yaml.Node, rel []string) {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				walk(n.Content[i+1], append(rel[:len(rel):len(rel)], n.Content[i].Value))
			}
		case yaml.SequenceNode:
			for i, c := range n.Content {
				walk(c, append(rel[:len(rel):len(rel)], strconv.Itoa(i)))
			}
		case yaml.ScalarNode:
			if !allowedPlaceholderPath(rel) || !envPlaceRe.MatchString(n.Value) {
				return
			}
			path := "spec.service." + strings.Join(rel, ".")
			val, missing := substituteVars(n.Value, opts.Vars)
			if len(missing) > 0 {
				for _, m := range missing {
					issues = append(issues, Issue{File: d.File, Path: path, Line: lineFor(d.Root, strings.Split(path, ".")), Message: fmt.Sprintf("variable %s is not provided (pass it with a var flag)", m)})
				}
				return
			}
			for _, m := range envPlaceRe.FindAllStringSubmatch(n.Value, -1) {
				subst[path] = append(subst[path], m[1])
			}
			n.Value = val
			if rel[0] == "replicas" || rel[0] == "resources" {
				// Let the YAML resolver pick int or float so a number renders as one.
				n.Tag, n.Style = "", 0
			}
		}
	}
	if svc != nil {
		for _, k := range []string{"replicas", "resources", "domains", "labels", "tolerations"} {
			if v := mapValue(svc, k); v != nil {
				walk(v, []string{k})
			}
		}
	}
	return &cp, subst, issues
}

// hideSubstituted keeps a substituted value out of schema messages: the field
// path and the variable name are enough to fix it.
func hideSubstituted(in []Issue, subst map[string][]string) []Issue {
	if len(subst) == 0 {
		return in
	}
	for i := range in {
		if names, ok := subst[in[i].Path]; ok {
			in[i].Message = fmt.Sprintf("the value from %s is not valid for this field", strings.Join(sortedUnique(names), ", "))
		}
	}
	return in
}

func cloneNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, ch := range n.Content {
		c.Content[i] = cloneNode(ch)
	}
	return &c
}

// secretRefMapping reads { secret: {conn, path, key} } and { secretRef: {connection, path, key} }.
// found is true when the node used one of those object forms; text is "" after an issue was recorded.
func secretRefMapping(vn *yaml.Node, path string, s *issueSink) (text string, found bool) {
	n := mapValue(vn, "secret")
	if n == nil || n.Kind != yaml.MappingNode {
		n = mapValue(vn, "secretRef")
	}
	if n == nil || n.Kind != yaml.MappingNode {
		return "", false
	}
	var in struct {
		Conn       string `yaml:"conn"`
		Connection string `yaml:"connection"`
		Path       string `yaml:"path"`
		Key        string `yaml:"key"`
		Version    int    `yaml:"version"`
	}
	if err := n.Decode(&in); err != nil {
		s.at(path, "secret reference must have conn, path and key")
		return "", true
	}
	if in.Conn == "" {
		in.Conn = in.Connection
	}
	ref, err := secretsource.RefSpec{Conn: in.Conn, Path: in.Path, Key: in.Key, Version: in.Version}.Ref()
	if err != nil {
		s.at(path, "invalid secret reference: %v", err)
		return "", true
	}
	return ref.String(), true
}
