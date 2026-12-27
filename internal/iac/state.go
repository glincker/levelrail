package iac

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

type liveApp struct {
	wire    wireApp
	raw     map[string]any
	secrets map[string]bool
	// jobs is nil until read; it is read only for apps that declare jobs.
	jobs map[string]wireJob
	// rollout is nil when the app has no saved policy or it was not read.
	rollout *rolloutFields
	// files holds the live non-secret inline files; nil until read.
	files []fileFields
	// source is nil when no repository is connected or it was not read.
	source   *wireGitSource
	snapshot *wireSnapshot
}

// State is the live control plane data a plan needs, read through the API
// with the caller's own permissions. A read the caller may not perform is
// recorded in denied instead of failing the whole plan.
type State struct {
	// allowWeaken is copied from the load context because the planner has none.
	allowWeaken  bool
	projects     map[string]wireProject
	projectsByID map[string]wireProject
	envs         map[string]wireEnvironment
	envsByID     map[string]wireEnvironment
	tags         map[string]wireTag
	// credentials holds live registry credential names; read only when an App declares one.
	credentials map[string]bool
	// gitConns holds saved git connections by label; read only when an App names one.
	gitConns  map[string][]wireGitConnection
	databases map[string]wireDatabase
	// backupTargets is read only when a Database declares a backup; names map both ways.
	backupTargets     map[string]wireBackupTarget
	backupTargetNames map[string]string
	backupTargetDupes map[string]bool
	nodes             map[string]*liveNode
	nodeDupes         map[string]bool
	nodeNames         map[string]string
	profiles          map[string]wireProfile
	// settings maps a declared key to its live value; nil means the key is unknown.
	settings map[string]*liveSetting
	// proxy is the live managed proxy, read only when a ProxyIntegration is declared.
	proxy     *liveProxy
	apps      map[string]*liveApp
	lbs       map[string]wireLB
	domains   map[string]*liveDomain
	pipelines map[string]map[string]wirePipeline
	alerts    map[string]map[string]wireAlert
	channels  map[string]string
	// channelList and channelDupes hold the same listing by name, for NotificationChannel documents.
	channelList  map[string]wireChannel
	channelDupes map[string]bool
	monitors     map[string]wireMonitor
	monitorDupes map[string]bool
	drains       map[string]wireDrain
	sinks        map[string]wireExportDestination
	// sinkTargets maps backup target ids to names for export destinations.
	sinkTargets map[string]string
	// zones holds the declared DNS zones found live, one entry per provider that has the name.
	zones              map[string][]*liveZone
	zoneProviderErrors map[string]string
	projectEnv         map[string]map[string]string
	envEnv             map[string]map[string]string
	managed            map[string]bool
	// protected holds managed apps that refuse deletes, so prune can refuse at plan time.
	protected map[string]bool
	// compose holds the latest stored revision of each declared compose App.
	compose    map[string]*liveCompose
	denied     map[string]error
	envsLoaded map[string]bool
	// ledger, when set, decides ownership and prune instead of the tag.
	ledger *Ledger
}

type idNames struct{ st *State }

func (n idNames) project(id string) string {
	if id == "" || n.st == nil {
		return ""
	}
	return n.st.projectsByID[id].Name
}

func (n idNames) environment(id string) string {
	if id == "" || n.st == nil {
		return ""
	}
	return n.st.envsByID[id].Name
}

func envKey(project, name string) string { return project + "/" + name }

func newState() *State {
	return &State{
		projects: map[string]wireProject{}, projectsByID: map[string]wireProject{}, envs: map[string]wireEnvironment{}, envsByID: map[string]wireEnvironment{},
		tags: map[string]wireTag{}, credentials: map[string]bool{}, gitConns: map[string][]wireGitConnection{}, databases: map[string]wireDatabase{}, backupTargets: map[string]wireBackupTarget{}, backupTargetNames: map[string]string{}, backupTargetDupes: map[string]bool{}, nodes: map[string]*liveNode{}, nodeDupes: map[string]bool{}, nodeNames: map[string]string{}, profiles: map[string]wireProfile{}, settings: map[string]*liveSetting{}, apps: map[string]*liveApp{}, lbs: map[string]wireLB{}, domains: map[string]*liveDomain{},
		pipelines: map[string]map[string]wirePipeline{}, alerts: map[string]map[string]wireAlert{}, channels: map[string]string{}, zones: map[string][]*liveZone{},
		projectEnv: map[string]map[string]string{}, envEnv: map[string]map[string]string{}, managed: map[string]bool{}, protected: map[string]bool{}, compose: map[string]*liveCompose{}, denied: map[string]error{}, envsLoaded: map[string]bool{},
	}
}

// IsUnavailable reports whether err says the feature is not configured.
func IsUnavailable(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusNotImplemented
}

func (st *State) note(key string, err error) error {
	if IsDenied(err) || IsUnavailable(err) {
		st.denied[key] = err
		return nil
	}
	return err
}

// Load reads the live state the resources and prune scope need.
func Load(ctx context.Context, d Doer, res []*Resource, opts Options) (*State, error) {
	st := newState()
	st.ledger = ledgerFrom(ctx)
	st.allowWeaken = allowWeakenFrom(ctx)
	l := loader{d: d, st: st}
	if err := l.base(ctx, res); err != nil {
		return nil, err
	}
	appNames := referencedApps(res)
	switch {
	case st.ledger != nil:
		for _, e := range st.ledger.Owned {
			if e.Kind == KindApp {
				st.managed[strings.TrimPrefix(e.Key, string(KindApp)+"/")] = true
			}
		}
		if opts.Prune {
			st.ledger.ledgerApps(res, appNames)
		}
	case opts.Prune && opts.Source != "":
		if err := l.managedApps(ctx, opts.Source, appNames); err != nil {
			return nil, err
		}
	}
	for _, name := range sortedKeys(appNames) {
		if err := l.app(ctx, name); err != nil {
			return nil, err
		}
	}
	for _, r := range res {
		if r.compose != nil {
			if err := l.composeOf(ctx, r.Name); err != nil {
				return nil, err
			}
		}
	}
	if err := l.domains(ctx, res); err != nil {
		return nil, err
	}
	if err := l.scoped(ctx, res); err != nil {
		return nil, err
	}
	if st.ledger != nil && opts.Prune {
		if err := l.loadLedger(ctx, st.ledger, res); err != nil {
			return nil, err
		}
	}
	for _, name := range st.ManagedApps() {
		if err := l.protection(ctx, name); err != nil {
			return nil, err
		}
		if err := l.lb(ctx, name); err != nil {
			return nil, err
		}
	}
	return st, nil
}

func referencedApps(res []*Resource) map[string]bool {
	out := map[string]bool{}
	for _, r := range res {
		switch r.Kind {
		case KindApp, KindLoadBalancer:
			out[r.Name] = true
		case KindDomain:
			if a, _ := r.Fields["app"].(string); a != "" {
				out[a] = true
			}
			for _, a := range routeApps(r.Fields) {
				out[a] = true
			}
		case KindPipeline, KindAlertRule, KindCronJob:
			out[r.Scope] = true
		}
	}
	return out
}

type loader struct {
	d  Doer
	st *State
}

func (l loader) get(ctx context.Context, path string, out any) error {
	return l.d.Do(ctx, http.MethodGet, path, nil, out)
}

// fetch reads path; a permission failure is recorded under key and is not
// fatal, anything else is.
func (l loader) fetch(ctx context.Context, key, what, path string, out any) error {
	err := l.get(ctx, path, out)
	if err == nil {
		return nil
	}
	return l.st.note(key, fmt.Errorf("%s: %w", what, err))
}

func (l loader) base(ctx context.Context, res []*Resource) error {
	var projects []wireProject
	if err := l.fetch(ctx, "projects", "list projects", "/api/v1/projects", &projects); err != nil {
		return err
	}
	for _, p := range projects {
		l.st.projects[p.Name] = p
		l.st.projectsByID[p.ID] = p
	}
	var tags []wireTag
	if err := l.fetch(ctx, "tags", "list tags", "/api/v1/tags", &tags); err != nil {
		return err
	}
	for _, t := range tags {
		l.st.tags[t.Name] = t
	}
	var dbs []wireDatabase
	if err := l.fetch(ctx, "databases", "list databases", "/api/v1/databases", &dbs); err != nil {
		return err
	}
	for _, db := range dbs {
		l.st.databases[db.Name] = db
	}
	if err := l.backupTargets(ctx, res); err != nil {
		return err
	}
	if err := l.registryCredentials(ctx, res); err != nil {
		return err
	}
	if err := l.gitConnections(ctx, res); err != nil {
		return err
	}
	if err := l.nodes(ctx, res); err != nil {
		return err
	}
	if err := l.connectionProfiles(ctx, res); err != nil {
		return err
	}
	if err := l.settings(ctx, res); err != nil {
		return err
	}
	if err := l.proxyIntegration(ctx, res); err != nil {
		return err
	}
	if err := l.dnsZones(ctx, res); err != nil {
		return err
	}
	if err := l.logSinks(ctx, res); err != nil {
		return err
	}
	for _, r := range res {
		if r.Kind == KindMonitor {
			if err := l.monitors(ctx); err != nil {
				return err
			}
			break
		}
	}
	for _, r := range res {
		if r.Kind == KindAlertRule || r.Kind == KindNotificationChannel {
			return l.channels(ctx)
		}
	}
	return nil
}

func (l loader) channels(ctx context.Context) error {
	var chans []wireChannel
	if err := l.fetch(ctx, "channels", "list notification channels", "/api/v1/notification-channels", &chans); err != nil {
		return err
	}
	l.st.channelList, l.st.channelDupes = map[string]wireChannel{}, map[string]bool{}
	for _, c := range chans {
		if _, seen := l.st.channelList[c.Name]; seen {
			l.st.channelDupes[c.Name] = true
		}
		l.st.channels[c.Name] = c.ID
		l.st.channelList[c.Name] = c
	}
	return nil
}

func (l loader) managedApps(ctx context.Context, source string, apps map[string]bool) error {
	tag, ok := l.st.tags[tagManagedPre+source]
	if !ok {
		return nil
	}
	var members []struct {
		Name string `json:"name"`
	}
	if err := l.fetch(ctx, "managed", "list apps managed by "+source, "/api/v1/tags/"+esc(tag.ID)+"/apps", &members); err != nil {
		return err
	}
	for _, m := range members {
		l.st.managed[m.Name] = true
		apps[m.Name] = true
	}
	return nil
}

// protection records whether a managed app is protected; a missing app is not.
func (l loader) protection(ctx context.Context, name string) error {
	var res struct {
		Protected bool `json:"protected"`
	}
	if err := l.get(ctx, "/api/v1/apps/"+esc(name)+"/protection", &res); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return l.st.note(resourceKey(KindApp, "", name), fmt.Errorf("read protection of app %s: %w", name, err))
	}
	if res.Protected {
		l.st.protected[name] = true
	}
	return nil
}

func (l loader) app(ctx context.Context, name string) error {
	var raw map[string]any
	key := resourceKey(KindApp, "", name)
	if err := l.get(ctx, "/api/v1/apps/"+esc(name), &raw); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return l.st.note(key, fmt.Errorf("read app %s: %w", name, err))
	}
	var w wireApp
	if err := remarshal(raw, &w); err != nil {
		return fmt.Errorf("decode app %s: %w", name, err)
	}
	la := &liveApp{wire: w, raw: raw, secrets: map[string]bool{}}
	l.st.apps[name] = la
	var keys []wireSecretKey
	if err := l.get(ctx, "/api/v1/apps/"+esc(name)+"/secrets", &keys); err != nil {
		var se *StatusError
		if !errors.As(err, &se) {
			return fmt.Errorf("list secrets for %s: %w", name, err)
		}
	}
	for _, k := range keys {
		la.secrets[k.Key] = true
	}
	return nil
}

func (l loader) envsOf(ctx context.Context, project string) error {
	p, ok := l.st.projects[project]
	if !ok || l.st.envsLoaded[project] {
		return nil
	}
	l.st.envsLoaded[project] = true
	var envs []wireEnvironment
	if err := l.fetch(ctx, "environments/"+project, "list environments of "+project, "/api/v1/projects/"+esc(p.ID)+"/environments", &envs); err != nil {
		return err
	}
	for _, e := range envs {
		l.st.envs[envKey(project, e.Name)] = e
		l.st.envsByID[e.ID] = e
	}
	return nil
}

func (l loader) scoped(ctx context.Context, res []*Resource) error {
	loadEnvs := func(project string) error { return l.envsOf(ctx, project) }
	for _, r := range res {
		if err := l.scopedOne(ctx, r, loadEnvs); err != nil {
			return err
		}
	}
	for _, a := range l.st.apps {
		if a.wire.ProjectID != "" {
			if p, ok := l.st.projectsByID[a.wire.ProjectID]; ok {
				if err := loadEnvs(p.Name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (l loader) scopedOne(ctx context.Context, r *Resource, loadEnvs func(string) error) error {
	switch r.Kind {
	case KindProject:
		if p, ok := l.st.projects[r.Name]; ok {
			return l.envMap(ctx, "/api/v1/projects/"+esc(p.ID)+"/env", "projects/"+r.Name, l.st.projectEnv, r.Name)
		}
	case KindEnvironment:
		if err := loadEnvs(r.Scope); err != nil {
			return err
		}
		if e, ok := l.st.envs[envKey(r.Scope, r.Name)]; ok {
			return l.envMap(ctx, "/api/v1/environments/"+esc(e.ID)+"/env", r.Key(), l.st.envEnv, envKey(r.Scope, r.Name))
		}
	case KindApp:
		if _, declared := r.Fields["jobs"]; declared {
			if err := l.jobsOf(ctx, r.Name); err != nil {
				return err
			}
		}
		if _, declared := r.Fields["files"]; declared {
			if err := l.filesOf(ctx, r.Name); err != nil {
				return err
			}
		}
		if _, declared := r.Fields["rollout"]; declared {
			if err := l.rolloutOf(ctx, r.Name); err != nil {
				return err
			}
		}
		if _, declared := r.Fields["source"]; declared {
			if err := l.gitSourceOf(ctx, r.Name); err != nil {
				return err
			}
		}
		if _, declared := r.Fields["preDeploySnapshot"]; declared {
			if err := l.snapshotOf(ctx, r.Name); err != nil {
				return err
			}
		}
		if p := stringField(r.Fields, "project"); p != "" {
			return loadEnvs(p)
		}
	case KindLoadBalancer:
		return l.lb(ctx, r.Name)
	case KindPipeline:
		return l.pipelinesOf(ctx, r.Scope)
	case KindAlertRule:
		return l.alertsOf(ctx, r.Scope)
	case KindCronJob:
		return l.jobsOf(ctx, r.Scope)
	}
	return nil
}

func intField(f map[string]any, k string) int {
	n, _ := f[k].(int)
	return n
}

func stringField(f map[string]any, k string) string {
	s, _ := f[k].(string)
	return s
}

func (l loader) envMap(ctx context.Context, path, key string, dst map[string]map[string]string, id string) error {
	var m map[string]string
	if err := l.get(ctx, path, &m); err != nil {
		return l.st.note(key, fmt.Errorf("read env of %s: %w", key, err))
	}
	dst[id] = m
	return nil
}

func (l loader) lb(ctx context.Context, app string) error {
	if _, ok := l.st.apps[app]; !ok {
		return nil
	}
	var lb wireLB
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/loadbalancer", &lb); err != nil {
		if IsFeatureOff(err) {
			// Feature off means no load balancer can exist, so there is nothing to read.
			return nil
		}
		return l.st.note(resourceKey(KindLoadBalancer, "", app), fmt.Errorf("read load balancer of %s: %w", app, err))
	}
	l.st.lbs[app] = lb
	return nil
}

func (l loader) jobsOf(ctx context.Context, app string) error {
	la, ok := l.st.apps[app]
	if !ok || la.jobs != nil {
		return nil
	}
	var list []wireJob
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/jobs", &list); err != nil {
		return l.st.note("jobs/"+app, fmt.Errorf("list jobs of %s: %w", app, err))
	}
	la.jobs = make(map[string]wireJob, len(list))
	for _, j := range list {
		if j.Name != "" {
			la.jobs[j.Name] = j
		}
	}
	return nil
}

// liveFiles reads an app's inline files; secret files are write-only and skipped.
func (l loader) liveFiles(ctx context.Context, app string) ([]fileFields, error) {
	var res struct {
		Files []struct {
			fileFields
			Secret bool `json:"secret"`
		} `json:"files"`
	}
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/files", &res); err != nil {
		return nil, err
	}
	var out []fileFields
	for _, f := range res.Files {
		if !f.Secret {
			out = append(out, f.fileFields)
		}
	}
	return out, nil
}

func (l loader) filesOf(ctx context.Context, app string) error {
	la, ok := l.st.apps[app]
	if !ok {
		return nil
	}
	files, err := l.liveFiles(ctx, app)
	if err != nil {
		return l.st.note("files/"+app, fmt.Errorf("read files of %s: %w", app, err))
	}
	la.files = files
	return nil
}

// rolloutOf reads the saved rollout policy; an app without one stays nil.
func (l loader) rolloutOf(ctx context.Context, app string) error {
	la, ok := l.st.apps[app]
	if !ok {
		return nil
	}
	var res struct {
		Policy rolloutFields `json:"policy"`
	}
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/rollout", &res); err != nil {
		return l.st.note("rollout/"+app, fmt.Errorf("read rollout of %s: %w", app, err))
	}
	if res.Policy != (rolloutFields{}) {
		la.rollout = &res.Policy
	}
	return nil
}

func (l loader) pipelinesOf(ctx context.Context, app string) error {
	if _, ok := l.st.apps[app]; !ok || l.st.pipelines[app] != nil {
		return nil
	}
	var list []wirePipeline
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/pipelines", &list); err != nil {
		return l.st.note("pipelines/"+app, fmt.Errorf("list pipelines of %s: %w", app, err))
	}
	m := map[string]wirePipeline{}
	for _, p := range list {
		if p.YAML == "" {
			var full wirePipeline
			if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/pipelines/"+esc(p.Name), &full); err == nil {
				p = full
			}
		}
		m[p.Name] = p
	}
	l.st.pipelines[app] = m
	return nil
}

func (l loader) alertsOf(ctx context.Context, app string) error {
	if _, ok := l.st.apps[app]; !ok || l.st.alerts[app] != nil {
		return nil
	}
	var list []wireAlert
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/alerts", &list); err != nil {
		return l.st.note("alerts/"+app, fmt.Errorf("list alert rules of %s: %w", app, err))
	}
	m := map[string]wireAlert{}
	for _, a := range list {
		m[a.Name] = a
	}
	l.st.alerts[app] = m
	return nil
}

// ManagedApps lists the apps this apply owns: the ledger's apps for a stack,
// otherwise those carrying the source's managed-by tag.
func (st *State) ManagedApps() []string {
	out := make([]string, 0, len(st.managed))
	for n := range st.managed {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// registryCredentials lists credential names only when an App references one.
func (l loader) registryCredentials(ctx context.Context, res []*Resource) error {
	want := false
	for _, r := range res {
		want = want || (r.Kind == KindApp && stringField(r.Fields, "registryCredential") != "")
	}
	if !want {
		return nil
	}
	var list []struct {
		Name string `json:"name"`
	}
	if err := l.fetch(ctx, keyRegistryList, "list registry credentials", "/api/v1/registry-credentials", &list); err != nil {
		return err
	}
	for _, c := range list {
		l.st.credentials[c.Name] = true
	}
	return nil
}

const keyRegistryList = "registry-list"
