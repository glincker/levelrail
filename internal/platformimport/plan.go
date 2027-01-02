package platformimport

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// Labels stamped on every imported resource. The source-id label is what
// makes a re-run idempotent and lets an operator find imports to delete.
const (
	LabelSourceID       = "import/source-id"
	LabelSourcePlatform = "import/source-platform"
	LabelSourceName     = "import/source-name"
	// LabelSession ties a staged app to the guided import session that created it.
	LabelSession = "import/session"
)

// Item statuses in a Report.
const (
	StatusMapped         = "mapped"
	StatusNeedsAttention = "needs-attention"
	StatusUnsupported    = "unsupported"
	StatusAlready        = "already-imported"
	StatusSkipped        = "skipped"
	StatusCreated        = "created"
	StatusFailed         = "failed"
)

// Collision modes for a target name that is already taken.
const (
	CollisionSuffix = "suffix"
	CollisionSkip   = "skip"
)

// PlanOptions steer mapping.
type PlanOptions struct {
	// Only restricts the plan to these source ids or source names. Empty means all.
	Only []string
	// Collision is CollisionSuffix (default) or CollisionSkip.
	Collision string
	// ExistingApps maps an import label value (platform:sourceID) to the
	// app already created for it. TakenApps is every app name in use.
	ExistingApps map[string]string
	TakenApps    map[string]bool
	// ExistingDatabases maps a database name to "engine:version".
	ExistingDatabases map[string]string
	// ExistingEnvironments holds "project/environment" keys that already exist.
	ExistingEnvironments map[string]bool
	// DBVersions is the engine version the user chose per engine, and
	// LatestDBVersions the newest catalog version per engine. Both fill in
	// databases whose source reports no version.
	DBVersions       map[string]string
	LatestDBVersions map[string]string
	// IngressAddress is this install's public address, the new DNS target.
	IngressAddress string
}

// HealthPlan is an HTTP readiness probe, or an exec probe when Exec is set.
type HealthPlan struct {
	Path            string
	Exec            []string
	IntervalSeconds int
	TimeoutSeconds  int
	Failures        int
}

// VolumePlan is a named volume or bind mount.
type VolumePlan struct {
	Name          string
	HostPath      string
	ContainerPath string
	ReadOnly      bool
}

// AppPlan is one app create request. Secrets holds plaintext and is never
// serialized.
type AppPlan struct {
	SourceID    string            `json:"source_id"`
	SourceName  string            `json:"source_name"`
	Name        string            `json:"name"`
	Image       string            `json:"image"`
	Port        int               `json:"port"`
	Env         map[string]string `json:"env,omitempty"`
	Secrets     map[string]string `json:"-"`
	Domains     []string          `json:"domains,omitempty"`
	Volumes     []VolumePlan      `json:"volumes,omitempty"`
	Replicas    int               `json:"replicas"`
	Health      *HealthPlan       `json:"health,omitempty"`
	MemoryBytes int64             `json:"memory_bytes,omitempty"`
	NanoCPUs    int64             `json:"nano_cpus,omitempty"`
	Labels      map[string]string `json:"labels"`
	Project     string            `json:"project,omitempty"`
	Environment string            `json:"environment,omitempty"`
	GitURL      string            `json:"git_url,omitempty"`
	GitBranch   string            `json:"git_branch,omitempty"`
	BuildMethod string            `json:"build_method,omitempty"`
	BuildPath   string            `json:"build_path,omitempty"`
	// BaseDirectory is the build context, relative to the repository root.
	BaseDirectory string     `json:"base_directory,omitempty"`
	Crons         []CronPlan `json:"crons,omitempty"`
	// Processes go to app.yaml only: a direct import never starts a source's commands.
	Processes []Process    `json:"processes,omitempty"`
	Policy    DomainPolicy `json:"-"`
	// UnreadSecrets names secret variables the source would not reveal.
	UnreadSecrets []string `json:"-"`
}

// CronPlan is a scheduled command that becomes a scheduled job on the new app.
type CronPlan struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
}

// DatabasePlan is one managed database create request (empty, no data).
type DatabasePlan struct {
	SourceID    string `json:"source_id"`
	SourceName  string `json:"source_name"`
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	Project     string `json:"project,omitempty"`
	Environment string `json:"environment,omitempty"`
}

// EnvironmentPlan is one project environment to create before its apps.
type EnvironmentPlan struct {
	SourceID string `json:"source_id"`
	Project  string `json:"project"`
	Name     string `json:"name"`
}

// Item is one report row.
type Item struct {
	Kind       string   `json:"kind"`
	SourceID   string   `json:"source_id"`
	SourceName string   `json:"source_name"`
	Target     string   `json:"target,omitempty"`
	Status     string   `json:"status"`
	Reasons    []string `json:"reasons,omitempty"`
	Manual     []string `json:"manual,omitempty"`
	// Cutover is the switch cost of an app, additive in the JSON.
	Cutover *Cutover `json:"cutover,omitempty"`
}

// Downtime classes of a cutover.
const (
	DowntimeNone     = "none"
	DowntimeSeconds  = "seconds"
	DowntimeDataCopy = "data-copy"
)

// DNSStep is one record to change at cutover.
type DNSStep struct {
	Domain  string `json:"domain"`
	Current string `json:"current,omitempty"`
	New     string `json:"new,omitempty"`
}

// DataCopyStep is a volume whose data moves before the switch.
type DataCopyStep struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// Cutover is what switching one app to this install costs.
type Cutover struct {
	Downtime   string         `json:"downtime"`
	SideBySide bool           `json:"side_by_side"`
	DNS        []DNSStep      `json:"dns,omitempty"`
	DataToCopy []DataCopyStep `json:"data_to_copy,omitempty"`
}

// Report is the per-item outcome of a discover, plan or apply.
type Report struct {
	Platform Platform       `json:"platform"`
	Items    []Item         `json:"items"`
	Counts   map[string]int `json:"counts"`
	Notes    []string       `json:"notes,omitempty"`
}

// Plan is the mapped result of a Discovery.
type Plan struct {
	Environments []EnvironmentPlan
	Apps         []AppPlan
	Databases    []DatabasePlan
	Report       Report
	serverAddr   map[string]string
}

// DataNote is added to every report that contains databases.
const DataNote = "Databases are created empty. Copy the data in with the data copy step (dashboard: Settings, Import from another platform; CLI: migrate db-copy), which verifies row counts."

var (
	nonNameRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// SanitizeName turns a source name into a valid resource name.
func SanitizeName(s string) string {
	s = strings.Trim(nonNameRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		s = "imported"
	}
	if s[0] < 'a' || s[0] > 'z' {
		s = "app-" + s
	}
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return s
}

func wanted(only []string, id, name string) bool {
	if len(only) == 0 {
		return true
	}
	for _, o := range only {
		if o == id || strings.EqualFold(o, name) {
			return true
		}
	}
	return false
}

func uniqueName(base string, taken map[string]bool) string {
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		if cand := numberedName(base, i); !taken[cand] {
			return cand
		}
	}
}

// numberedName is the i-th choice for base: base itself, then base-2, base-3.
func numberedName(base string, i int) string {
	if i < 2 {
		return base
	}
	suffix := fmt.Sprintf("-%d", i)
	if len(base)+len(suffix) > 40 {
		base = strings.TrimRight(base[:40-len(suffix)], "-")
	}
	return base + suffix
}

// BuildPlan maps a Discovery onto create requests and a Report.
func BuildPlan(d *Discovery, o PlanOptions) *Plan {
	p := &Plan{Report: Report{Platform: d.Platform, Counts: map[string]int{}}, serverAddr: map[string]string{}}
	for _, sv := range d.Servers {
		p.serverAddr[sv.Name] = sv.Address
	}
	taken := map[string]bool{}
	for n := range o.TakenApps {
		taken[n] = true
	}
	dbTaken := map[string]bool{}
	for n := range o.ExistingDatabases {
		dbTaken[n] = true
	}
	seen := map[string]bool{}
	for _, a := range d.Apps {
		if !wanted(o.Only, a.SourceID, a.Name) || seen[a.SourceID] {
			continue
		}
		seen[a.SourceID] = true
		p.planApp(d.Platform, a, o, taken)
	}
	// Apps and databases share one name namespace, so planned and existing app names are taken too.
	for n := range taken {
		dbTaken[n] = true
	}
	claimed := map[string]bool{}
	for _, db := range d.Databases {
		if !wanted(o.Only, db.SourceID, db.Name) {
			continue
		}
		p.planDatabase(db, o, dbTaken, claimed)
	}
	p.planEnvironments(d, o)
	for _, c := range d.ComposeApps {
		if !wanted(o.Only, c.SourceID, c.Name) {
			continue
		}
		p.planCompose(c)
	}
	for _, u := range d.Unsupported {
		if !wanted(o.Only, u.SourceID, u.Name) {
			continue
		}
		p.add(Item{Kind: u.Kind, SourceID: u.SourceID, SourceName: u.Name, Status: StatusUnsupported,
			Reasons: []string{u.Reason}, Manual: nonEmpty(u.Manual)})
	}
	if len(p.Databases) > 0 {
		p.Report.Notes = append(p.Report.Notes, DataNote)
	}
	p.Report.Notes = append(p.Report.Notes, d.Warnings...)
	sort.SliceStable(p.Report.Items, func(i, j int) bool { return p.Report.Items[i].Kind < p.Report.Items[j].Kind })
	return p
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

func (p *Plan) add(it Item) {
	p.Report.Items = append(p.Report.Items, it)
	p.Report.Counts[it.Status]++
}

func (p *Plan) planApp(platform Platform, a App, o PlanOptions, taken map[string]bool) {
	key := string(platform) + ":" + a.SourceID
	item := Item{Kind: "app", SourceID: a.SourceID, SourceName: a.Name}
	if existing, ok := o.ExistingApps[key]; ok {
		item.Target, item.Status = existing, StatusAlready
		item.Reasons = []string{"already imported by an earlier run"}
		p.add(item)
		return
	}
	base := SanitizeName(a.Name)
	name := base
	if taken[base] {
		if o.Collision == CollisionSkip {
			item.Status = StatusSkipped
			item.Reasons = []string{fmt.Sprintf("an app named %q already exists", base)}
			p.add(item)
			return
		}
		name = uniqueName(base, taken)
		item.Reasons = append(item.Reasons, fmt.Sprintf("name %q was taken, imported as %q", base, name))
		item.Status = StatusNeedsAttention
	}
	taken[name] = true
	item.Target = name
	plan := AppPlan{SourceID: a.SourceID, SourceName: a.Name, Name: name, Port: a.Port, Replicas: a.Replicas,
		Domains: a.Domains, MemoryBytes: a.MemoryBytes, NanoCPUs: a.NanoCPUs, Project: a.Project, Environment: a.Environment,
		GitURL: a.GitURL, GitBranch: a.GitBranch, BuildMethod: a.BuildMethod, BuildPath: a.BuildPath, BaseDirectory: a.Build.BaseDirectory,
		Labels: map[string]string{LabelSourceID: key, LabelSourcePlatform: string(platform), LabelSourceName: a.Name}}
	attention := func(reason, manual string) {
		item.Status = StatusNeedsAttention
		item.Reasons = append(item.Reasons, reason)
		if manual != "" {
			item.Manual = append(item.Manual, manual)
		}
	}
	if plan.Replicas < 1 {
		plan.Replicas = 1
	}
	if plan.Port == 0 {
		plan.Port = 80
		attention("no port found in the source, defaulted to 80", "set the correct port in the app settings")
	}
	switch a.Kind {
	case SourceImage:
		plan.Image = a.Image
		if plan.Image == "" {
			plan.Image = name + ":pending"
			attention("the source image name is empty", "set the image and deploy")
		}
	case SourceGit:
		plan.Image = name + ":pending"
		attention("the app builds from git; it is created without a running build", "connect the repository "+a.GitURL+" ("+a.GitBranch+"), set credentials if it is private, then run a build")
	default:
		plan.Image = name + ":pending"
	}
	splitEnv(&plan, a.Env, attention)
	for _, v := range a.Volumes {
		switch {
		case v.Name != "" && v.ContainerPath != "":
			plan.Volumes = append(plan.Volumes, VolumePlan{Name: SanitizeName(v.Name), ContainerPath: v.ContainerPath, ReadOnly: v.ReadOnly})
			if v.HostPath != "" {
				attention("host folder "+v.HostPath+" becomes a named volume at "+v.ContainerPath, "copy the data from "+v.HostPath+" into the new volume")
			}
		case v.HostPath != "" && v.ContainerPath != "":
			plan.Volumes = append(plan.Volumes, VolumePlan{HostPath: v.HostPath, ContainerPath: v.ContainerPath, ReadOnly: v.ReadOnly})
			attention("bind mount "+v.HostPath+" needs the same path on this host and the root ability to save", "copy the data to "+v.HostPath+" on the target node")
		default:
			attention("a volume ("+v.Name+v.HostPath+" at "+v.ContainerPath+") was not imported: the source gave no usable name or mount path", "attach the storage by hand before starting")
		}
	}
	if len(plan.Volumes) > 0 {
		attention("volumes are created empty, their data is not migrated", "copy the data into the new volumes before starting (CLI: migrate volumes --source user@host prints the commands)")
	}
	if a.Health != nil && (a.Health.Path != "" || len(a.Health.Exec) > 0) {
		plan.Health = &HealthPlan{Path: a.Health.Path, Exec: a.Health.Exec, IntervalSeconds: a.Health.IntervalSeconds, TimeoutSeconds: a.Health.TimeoutSeconds, Failures: a.Health.Retries}
	}
	plan.Policy = a.Policy
	for _, c := range a.Crons {
		plan.Crons = append(plan.Crons, CronPlan{Name: SanitizeJobName(c.Name), Schedule: NormalizeSchedule(c.Schedule), Command: c.Command})
	}
	if len(plan.Crons) > 0 {
		item.Reasons = append(item.Reasons, fmt.Sprintf("%d cron job(s) become scheduled jobs", len(plan.Crons)))
	}
	plan.Processes = planProcesses(a.Processes, attention)
	for _, n := range a.Notes {
		attention(n.Reason, n.Manual)
	}
	if item.Status == "" {
		item.Status = StatusMapped
	}
	item.Cutover = p.cutoverFor(a, plan, o.IngressAddress)
	p.Apps = append(p.Apps, plan)
	p.add(item)
}

// planProcesses renames source processes to valid app.yaml names and says what is left to do.
func planProcesses(in []Process, attention func(string, string)) []Process {
	var out []Process
	taken := map[string]bool{}
	for _, p := range in {
		name := strings.TrimRight(truncate(SanitizeName(p.Name), maxProcessName), "-")
		if taken[name] || name == spec.ProcessWeb {
			attention(fmt.Sprintf("process %s was not imported: its name collides with another process", p.Name), "add it under processes: in app.yaml with another name")
			continue
		}
		taken[name] = true
		manual := "declare process " + name + " under processes: in app.yaml (--emit stack writes it), a direct import does not start it"
		what := fmt.Sprintf("process %s becomes a worker of this app with %d replica(s)", p.Name, p.Replicas)
		if name == spec.ProcessRelease {
			what = "the release process becomes the app's release command"
		}
		switch {
		case p.Command == "":
			what += ", its command is not known"
			manual += "; replace " + ProcessCommandPlaceholder + " with the command from the Procfile"
		case commandMayHoldSecret(p.Command):
			p.Command = ""
			what += ", its command may hold a credential and was left out"
			manual += "; replace " + ProcessCommandPlaceholder + " with the command, reading the credential from a secret"
		}
		attention(what, manual)
		p.Name = name
		out = append(out, p)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func splitEnv(plan *AppPlan, env []Env, attention func(string, string)) {
	plan.Env = map[string]string{}
	plan.Secrets = map[string]string{}
	var empty []string
	for _, e := range env {
		if e.Key == "" {
			continue
		}
		if e.Secret {
			if e.Value == "" {
				empty = append(empty, e.Key)
				continue
			}
			plan.Secrets[e.Key] = e.Value
			continue
		}
		plan.Env[e.Key] = e.Value
	}
	if len(empty) > 0 {
		sort.Strings(empty)
		plan.UnreadSecrets = empty
		attention("secret variables with no readable value were skipped: "+strings.Join(empty, ", "), "set them with the secrets command")
	}
	if len(plan.Env) == 0 {
		plan.Env = nil
	}
	if len(plan.Secrets) == 0 {
		plan.Secrets = nil
	}
}

// planDatabase walks base, base-2, ... so a re-run finds the copy an earlier
// run made. claimed holds the names other source databases already stand for.
func (p *Plan) planDatabase(db Database, o PlanOptions, taken, claimed map[string]bool) {
	item := Item{Kind: "database", SourceID: db.SourceID, SourceName: db.Name}
	if db.Version == "" {
		db.Version, item.Reasons = chooseDBVersion(db, o)
	}
	if db.Engine == "" || db.Version == "" {
		item.Status = StatusUnsupported
		item.Reasons = []string{"could not determine the engine or version"}
		item.Manual = []string{"create the database by hand with the right engine"}
		p.add(item)
		return
	}
	base := SanitizeName(db.Name)
	name := ""
	for i := 1; name == ""; i++ {
		cand := numberedName(base, i)
		if claimed[cand] {
			continue
		}
		existing, ok := o.ExistingDatabases[cand]
		switch {
		case ok && existing == db.Engine+":"+db.Version:
			claimed[cand] = true
			item.Target, item.Status = cand, StatusAlready
			item.Reasons = []string{"a database with this name, engine and version already exists, assumed to be from an earlier run"}
			p.add(item)
			return
		case ok && i == 1 && o.Collision == CollisionSkip:
			item.Status = StatusSkipped
			item.Reasons = []string{fmt.Sprintf("a database named %q already exists", base)}
			p.add(item)
			return
		case !ok && !taken[cand]:
			name = cand
		}
	}
	if name != base {
		item.Reasons = append(item.Reasons, fmt.Sprintf("name %q was taken, imported as %q", base, name))
	}
	claimed[name] = true
	taken[name] = true
	item.Target = name
	item.Status = StatusNeedsAttention
	item.Reasons = append(item.Reasons, "created empty, data is not migrated")
	item.Manual = []string{"copy the data into " + name + " with the data copy step (CLI: migrate db-copy " + name + "), then update the app's connection settings"}
	p.Databases = append(p.Databases, DatabasePlan{SourceID: db.SourceID, SourceName: db.Name, Name: name, Engine: db.Engine, Version: db.Version, Project: db.Project, Environment: db.Environment})
	p.add(item)
}

// EnvironmentKey is the identity of a project environment in plans and reports.
func EnvironmentKey(project, name string) string { return project + "/" + name }

// planEnvironments lists each source environment once. With Only set it keeps
// just the environments the planned apps and databases use.
func (p *Plan) planEnvironments(d *Discovery, o PlanOptions) {
	used := map[string]bool{}
	for _, a := range p.Apps {
		used[EnvironmentKey(a.Project, a.Environment)] = true
	}
	for _, db := range p.Databases {
		used[EnvironmentKey(db.Project, db.Environment)] = true
	}
	seen := map[string]bool{}
	for _, e := range d.Environments {
		key := EnvironmentKey(e.Project, e.Name)
		if seen[key] || (len(o.Only) > 0 && !used[key]) {
			continue
		}
		seen[key] = true
		item := Item{Kind: "environment", SourceID: key, SourceName: key, Target: key, Status: StatusMapped}
		if o.ExistingEnvironments[key] {
			item.Status = StatusAlready
			item.Reasons = []string{"this environment already exists, assumed to be from an earlier run"}
			p.add(item)
			continue
		}
		p.Environments = append(p.Environments, EnvironmentPlan{SourceID: key, Project: e.Project, Name: e.Name})
		p.add(item)
	}
}

// planCompose reports a stack; a blocked one carries the same reasons a manual compose deploy gives.
func (p *Plan) planCompose(c ComposeApp) {
	item := Item{Kind: "compose", SourceID: c.SourceID, SourceName: c.Name, Target: SanitizeName(c.Name), Status: StatusMapped,
		Manual: []string{"stage it with the migrate command and deploy it with the compose deploy command"}}
	if c.Verdict == ComposeBlocked {
		item.Status, item.Target, item.Reasons = StatusUnsupported, "", append([]string(nil), c.Blocked...)
	}
	for _, n := range c.Notes {
		item.Reasons = append(item.Reasons, n.Reason)
	}
	p.add(item)
}

// cutoverFor classes the switch cost: a DNS flip is seconds, moving volumes
// is a data copy, and an app with neither can run beside the old one.
func (p *Plan) cutoverFor(a App, plan AppPlan, ingress string) *Cutover {
	c := &Cutover{Downtime: DowntimeNone, SideBySide: true}
	current := p.serverAddr[a.Server]
	for _, d := range plan.Domains {
		c.DNS = append(c.DNS, DNSStep{Domain: d, Current: current, New: ingress})
	}
	if len(c.DNS) > 0 {
		c.Downtime = DowntimeSeconds
	}
	sizes := map[string]int64{}
	for _, v := range a.Volumes {
		sizes[SanitizeName(v.Name)] = v.SizeBytes
	}
	for _, v := range plan.Volumes {
		name := v.Name
		if name == "" {
			name = v.HostPath
			c.SideBySide = false
		}
		c.DataToCopy = append(c.DataToCopy, DataCopyStep{Name: name, SizeBytes: sizes[v.Name]})
	}
	if len(c.DataToCopy) > 0 {
		c.Downtime = DowntimeDataCopy
	}
	return c
}
