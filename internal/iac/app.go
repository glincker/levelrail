package iac

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type probeFields struct {
	Port            int               `json:"port,omitempty" yaml:"port,omitempty"`
	Path            string            `json:"path,omitempty" yaml:"path,omitempty"`
	Scheme          string            `json:"scheme,omitempty" yaml:"scheme,omitempty"`
	Host            string            `json:"host,omitempty" yaml:"host,omitempty"`
	Headers         map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	TLSSkipVerify   bool              `json:"tls_skip_verify,omitempty" yaml:"tls_skip_verify,omitempty"`
	FollowRedirects *bool             `json:"follow_redirects,omitempty" yaml:"follow_redirects,omitempty"`
	ExpectedStatus  string            `json:"expected_status,omitempty" yaml:"expected_status,omitempty"`
	Exec            []string          `json:"exec,omitempty" yaml:"exec,omitempty"`
	TCP             bool              `json:"tcp,omitempty" yaml:"tcp,omitempty"`
	Interval        string            `json:"interval,omitempty" yaml:"interval,omitempty"`
	Timeout         string            `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Failures        int               `json:"failures,omitempty" yaml:"failures,omitempty"`
}

type healthFields struct {
	Readiness    *probeFields `json:"readiness,omitempty" yaml:"readiness,omitempty"`
	Liveness     *probeFields `json:"liveness,omitempty" yaml:"liveness,omitempty"`
	Startup      *probeFields `json:"startup,omitempty" yaml:"startup,omitempty"`
	ReadyTimeout string       `json:"readyTimeout,omitempty" yaml:"readyTimeout,omitempty"`
}

// rolloutFields mirrors the app rollout policy; empty values inherit env defaults.
type rolloutFields struct {
	MaxSurge         string `json:"max_surge,omitempty" yaml:"max_surge,omitempty"`
	MaxUnavailable   string `json:"max_unavailable,omitempty" yaml:"max_unavailable,omitempty"`
	MinAvailable     string `json:"min_available,omitempty" yaml:"min_available,omitempty"`
	ProgressDeadline string `json:"progress_deadline,omitempty" yaml:"progress_deadline,omitempty"`
	MinReady         string `json:"min_ready,omitempty" yaml:"min_ready,omitempty"`
	DrainDelay       string `json:"drain_delay,omitempty" yaml:"drain_delay,omitempty"`
}

// fileFields is one non-secret inline file; secret files never appear in documents.
type fileFields struct {
	Path    string `json:"path" yaml:"path"`
	Content string `json:"content" yaml:"content"`
	Mode    string `json:"mode" yaml:"mode,omitempty"`
}

func filesFromSpec(in []spec.File) []fileFields {
	out := make([]fileFields, 0, len(in))
	for _, f := range in {
		mode := f.Mode
		if mode == "" {
			mode = spec.DefaultFileMode
		}
		out = append(out, fileFields{Path: path.Clean(f.Path), Content: f.Content, Mode: mode})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func rolloutFromSpec(r *spec.Rollout) *rolloutFields {
	if r == nil {
		return nil
	}
	out := rolloutFields{MaxSurge: r.MaxSurge, MaxUnavailable: r.MaxUnavailable, MinAvailable: r.MinAvailable, ProgressDeadline: r.ProgressDeadline, MinReady: r.MinReady, DrainDelay: r.DrainDelay}
	if out == (rolloutFields{}) {
		return nil
	}
	return &out
}

// placementFields are the scheduling rules of an app. A nil member is left
// alone; an empty list or empty affinity clears the stored rules.
type placementFields struct {
	Tolerations *[]placement.Toleration `json:"tolerations,omitempty"`
	Affinity    *placement.Affinity     `json:"affinity,omitempty"`
}

// normTolerations spells out the default operator and sorts, so live and
// declared lists compare equal.
func normTolerations(in []placement.Toleration) []placement.Toleration {
	out := make([]placement.Toleration, 0, len(in))
	for _, t := range in {
		if t.Operator == "" {
			t.Operator = placement.TolerationEqual
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		if a.Value != b.Value {
			return a.Value < b.Value
		}
		return a.Effect < b.Effect
	})
	return out
}

func placementFromSpec(tols []placement.Toleration, aff *placement.Affinity) *placementFields {
	if tols == nil && aff == nil {
		return nil
	}
	out := &placementFields{}
	if tols != nil {
		n := normTolerations(tols)
		out.Tolerations = &n
	}
	if aff != nil {
		a := *aff
		out.Affinity = &a
	}
	return out
}

func placementFromWire(a wireApp) *placementFields {
	var out placementFields
	if len(a.Tolerations) > 0 {
		n := normTolerations(a.Tolerations)
		out.Tolerations = &n
	}
	if a.Affinity != nil && !a.Affinity.Empty() {
		v := *a.Affinity
		out.Affinity = &v
	}
	if out.Tolerations == nil && out.Affinity == nil {
		return nil
	}
	return &out
}

type resourceFields struct {
	Memory     string     `json:"memory,omitempty" yaml:"memory,omitempty"`
	CPU        float64    `json:"cpu,omitempty" yaml:"cpu,omitempty"`
	SwapMemory string     `json:"swapMemory,omitempty" yaml:"swapMemory,omitempty"`
	CPUSet     string     `json:"cpuSet,omitempty" yaml:"cpuSet,omitempty"`
	GPU        *gpuFields `json:"gpu,omitempty" yaml:"gpu,omitempty"`
	// Requests is what placement and quota reserve; empty means the limits.
	Requests requestFields `json:"requests,omitzero" yaml:"requests,omitempty"`
}

type requestFields struct {
	Memory string  `json:"memory,omitempty" yaml:"memory,omitempty"`
	CPU    float64 `json:"cpu,omitempty" yaml:"cpu,omitempty"`
}

// securityFields is the declared per-app hardening; nil pointer fields inherit.
type securityFields struct {
	ReadOnlyRootfs *bool `json:"read_only_rootfs,omitempty" yaml:"read_only_rootfs,omitempty"`
}

func securityFromSpec(s *spec.Security) *securityFields {
	if s == nil || s.ReadOnlyRootfs == nil {
		return nil
	}
	on := *s.ReadOnlyRootfs
	return &securityFields{ReadOnlyRootfs: &on}
}

func securityFromStore(r *store.ServiceResources) *securityFields {
	if r == nil || r.ReadOnlyRootfs == nil {
		return nil
	}
	on := *r.ReadOnlyRootfs
	return &securityFields{ReadOnlyRootfs: &on}
}

type hookFields struct {
	PreDeploy  string `json:"preDeploy,omitempty" yaml:"preDeploy,omitempty"`
	PostDeploy string `json:"postDeploy,omitempty" yaml:"postDeploy,omitempty"`
}

// appFields is the canonical, comparable shape of an app on both the
// desired and the live side.
type appFields struct {
	Image string `json:"image"`
	// Source and Build are set together for an app built from its repository; Image is then unmanaged.
	Source *sourceFields `json:"source,omitempty"`
	Build  *buildFields  `json:"build,omitempty"`
	// RegistryCredential names a stored credential for private pulls; never a secret value.
	RegistryCredential string            `json:"registryCredential,omitempty"`
	Port               int               `json:"port"`
	HostPort           int               `json:"hostPort,omitempty"`
	BindAddress        string            `json:"bindAddress"`
	Replicas           int               `json:"replicas"`
	Strategy           string            `json:"strategy"`
	Domains            []string          `json:"domains,omitempty"`
	Env                map[string]string `json:"env,omitempty"`
	SecretEnv          []string          `json:"secretEnv,omitempty"`
	Resources          *resourceFields   `json:"resources,omitempty"`
	Security           *securityFields   `json:"security,omitempty"`
	Health             *healthFields     `json:"health,omitempty"`
	Hooks              *hookFields       `json:"hooks,omitempty"`
	Rollout            *rolloutFields    `json:"rollout,omitempty"`
	Files              []fileFields      `json:"files,omitempty"`
	Labels             map[string]string `json:"labels,omitempty"`
	Command            []string          `json:"command,omitempty"`
	// Entrypoint is unmanaged when undeclared, so a live override stays.
	Entrypoint  []string `json:"entrypoint,omitempty"`
	Project     string   `json:"project,omitempty"`
	Environment string   `json:"environment,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Connections maps an env var to "database.field"; never a value.
	Connections map[string]string `json:"connections,omitempty"`
	// SecretRefs maps an env var to a secret://conn/path#key reference; never a value.
	SecretRefs map[string]string    `json:"secretRefs,omitempty"`
	Jobs       map[string]jobFields `json:"jobs,omitempty"`
	// Volumes maps a logical volume name to its mount path; named volumes only.
	Volumes map[string]string `json:"volumes,omitempty"`
	// PublishedPorts is nil when undeclared, so live ports stay unmanaged; an empty list clears them.
	PublishedPorts *[]spec.PublishedPort `json:"publishedPorts,omitempty"`
	Restart        string                `json:"restart,omitempty"`
	// Placement is nil when undeclared, so live rules stay unmanaged.
	Placement *placementFields `json:"placement,omitempty"`
	// DNS is nil when undeclared, so live extra names stay unmanaged.
	DNS *dnsFields `json:"dns,omitempty"`
	// Egress is nil when undeclared, so a live policy stays unmanaged.
	Egress *egressFields `json:"egress,omitempty"`
	// Snapshot is nil when undeclared, so the live policy stays unmanaged.
	Snapshot *snapshotFields `json:"preDeploySnapshot,omitempty"`
}

// normPorts spells out the protocol and sorts, so live and declared lists compare equal.
func normPorts(in []spec.PublishedPort) []spec.PublishedPort {
	out := make([]spec.PublishedPort, 0, len(in))
	for _, p := range in {
		p.Protocol = p.EffectiveProtocol()
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.HostPort != b.HostPort {
			return a.HostPort < b.HostPort
		}
		if a.Protocol != b.Protocol {
			return a.Protocol < b.Protocol
		}
		return a.ContainerPort < b.ContainerPort
	})
	return out
}

var additiveApp = map[string]bool{"secretRefs": true, "domains": true, "env": true, "secretEnv": true, "labels": true, "tags": true, "connections": true, "volumes": true}

func memoryString(b int64) string {
	const mi = 1024 * 1024
	if b%(1024*mi) == 0 {
		return strconv.FormatInt(b/(1024*mi), 10) + "Gi"
	}
	return strconv.FormatInt(b/mi, 10) + "Mi"
}

func parseMemory(s string) (int64, error) {
	switch {
	case strings.HasSuffix(s, "Gi"):
		n, err := strconv.ParseInt(strings.TrimSuffix(s, "Gi"), 10, 64)
		return n << 30, err
	case strings.HasSuffix(s, "Mi"):
		n, err := strconv.ParseInt(strings.TrimSuffix(s, "Mi"), 10, 64)
		return n << 20, err
	}
	return 0, fmt.Errorf("invalid memory %q", s)
}

func probeFromSpec(p *spec.Probe) (*probeFields, error) {
	if p == nil {
		return nil, nil
	}
	iv, err := normDuration(p.Interval)
	if err != nil {
		return nil, err
	}
	to, err := normDuration(p.Timeout)
	if err != nil {
		return nil, err
	}
	return &probeFields{Port: p.Port, Path: p.Path, Scheme: p.Scheme, Host: p.Host, Headers: p.Headers, TLSSkipVerify: p.TLSSkipVerify, FollowRedirects: p.FollowRedirects,
		ExpectedStatus: string(p.ExpectedStatus), Exec: []string(p.Exec), TCP: p.TCP, Interval: iv, Timeout: to, Failures: p.Failures}, nil
}

func healthFromSpec(h *spec.Health) (*healthFields, error) {
	if h == nil {
		return nil, nil
	}
	var out healthFields
	var err error
	if out.Readiness, err = probeFromSpec(h.Readiness); err != nil {
		return nil, fmt.Errorf("readiness: %w", err)
	}
	if out.Liveness, err = probeFromSpec(h.Liveness); err != nil {
		return nil, fmt.Errorf("liveness: %w", err)
	}
	if out.Startup, err = probeFromSpec(h.Startup); err != nil {
		return nil, fmt.Errorf("startup: %w", err)
	}
	if out.ReadyTimeout, err = normDuration(h.ReadyTimeout); err != nil {
		return nil, fmt.Errorf("readyTimeout: %w", err)
	}
	return nonEmptyHealth(&out), nil
}

func nonEmptyHealth(h *healthFields) *healthFields {
	if h == nil || (h.Readiness == nil && h.Liveness == nil && h.Startup == nil && h.ReadyTimeout == "") {
		return nil
	}
	return h
}

func probeFromStore(p *store.ServiceProbe) *probeFields {
	if p == nil {
		return nil
	}
	return &probeFields{Port: p.Port, Path: p.Path, Scheme: p.Scheme, Host: p.Host, Headers: p.Headers, TLSSkipVerify: p.TLSSkipVerify, FollowRedirects: p.FollowRedirects,
		ExpectedStatus: p.ExpectedStatus, Exec: p.Exec, TCP: p.TCP, Interval: fmtDuration(p.Interval), Timeout: fmtDuration(p.Timeout), Failures: p.Failures}
}

func healthFromStore(h *store.ServiceHealth) *healthFields {
	if h == nil {
		return nil
	}
	return nonEmptyHealth(&healthFields{Readiness: probeFromStore(h.Readiness), Liveness: probeFromStore(h.Liveness), Startup: probeFromStore(h.Startup), ReadyTimeout: fmtDuration(h.ReadyTimeout)})
}

func resourcesFromSpec(r *spec.Resources) *resourceFields {
	if r == nil {
		return nil
	}
	out := resourceFields{Memory: r.Memory, CPU: r.CPU, SwapMemory: r.SwapMemory, CPUSet: r.CPUSet}
	if r.GPU != nil {
		out.GPU = gpuFrom(r.GPU.Count, r.GPU.Devices)
	}
	if r.Requests != nil {
		out.Requests = requestFields{Memory: r.Requests.Memory, CPU: r.Requests.CPU}
	}
	if out == (resourceFields{}) {
		return nil
	}
	return &out
}

func resourcesFromStore(r *store.ServiceResources) *resourceFields {
	if r == nil {
		return nil
	}
	out := resourceFields{CPUSet: r.CPUSetCPUs}
	if r.GPU != nil {
		out.GPU = gpuFrom(r.GPU.Count, r.GPU.DeviceIDs)
	}
	if r.MemoryBytes > 0 {
		out.Memory = memoryString(r.MemoryBytes)
	}
	if r.SwapMemoryBytes > 0 {
		out.SwapMemory = memoryString(r.SwapMemoryBytes)
	}
	if r.NanoCPUs > 0 {
		out.CPU = float64(r.NanoCPUs) / 1e9
	}
	if r.RequestMemoryBytes > 0 {
		out.Requests.Memory = memoryString(r.RequestMemoryBytes)
	}
	if r.RequestNanoCPUs > 0 {
		out.Requests.CPU = float64(r.RequestNanoCPUs) / 1e9
	}
	if out == (resourceFields{}) {
		return nil
	}
	return &out
}

func probeToStore(p *probeFields) *store.ServiceProbe {
	if p == nil {
		return nil
	}
	iv, _ := time.ParseDuration(p.Interval)
	to, _ := time.ParseDuration(p.Timeout)
	return &store.ServiceProbe{Port: p.Port, Path: p.Path, Scheme: p.Scheme, Host: p.Host, Headers: p.Headers, TLSSkipVerify: p.TLSSkipVerify, FollowRedirects: p.FollowRedirects,
		ExpectedStatus: p.ExpectedStatus, Exec: p.Exec, TCP: p.TCP, Interval: iv, Timeout: to, Failures: p.Failures}
}

func healthToStore(h *healthFields) *store.ServiceHealth {
	if h == nil {
		return nil
	}
	rt, _ := time.ParseDuration(h.ReadyTimeout)
	return &store.ServiceHealth{Readiness: probeToStore(h.Readiness), Liveness: probeToStore(h.Liveness), Startup: probeToStore(h.Startup), ReadyTimeout: rt}
}

func resourcesToStore(r *resourceFields) *store.ServiceResources {
	if r == nil {
		return nil
	}
	out := store.ServiceResources{CPUSetCPUs: r.CPUSet, NanoCPUs: int64(r.CPU * 1e9), GPU: gpuToStore(r.GPU)}
	if r.Memory != "" {
		out.MemoryBytes, _ = parseMemory(r.Memory)
	}
	if r.SwapMemory != "" {
		out.SwapMemoryBytes, _ = parseMemory(r.SwapMemory)
	}
	if r.Requests.Memory != "" {
		out.RequestMemoryBytes, _ = parseMemory(r.Requests.Memory)
	}
	out.RequestNanoCPUs = int64(r.Requests.CPU * 1e9)
	return &out
}

// appFromWire builds the canonical live shape; names resolves ids to names.
func appFromWire(a wireApp, names idNames) appFields {
	f := appFields{
		Image: a.Image, RegistryCredential: a.RegistryCredential, Port: a.Port, BindAddress: a.BindAddress, Replicas: a.Replicas, Strategy: a.Strategy,
		Domains: sortedUnique(a.Domains), Env: nonEmptyMap(a.Env), SecretEnv: sortedUnique(a.SecretEnv),
		Resources: resourcesFromStore(a.Resources), Security: securityFromStore(a.Resources), Health: healthFromStore(a.Health), Labels: nonEmptyMap(a.Labels),
		Command: a.Command, Entrypoint: a.Entrypoint, Project: names.project(a.ProjectID), Environment: names.environment(a.EnvironmentID), Tags: sortedUnique(a.Tags),
	}
	if a.HostPort != nil {
		f.HostPort = *a.HostPort
	}
	if len(a.PublishedPorts) > 0 {
		ports := normPorts(a.PublishedPorts)
		f.PublishedPorts = &ports
	}
	if a.Health != nil {
		f.Restart = a.Health.Restart
	}
	f.Placement = placementFromWire(a)
	f.DNS = dnsFromWire(a.DNSNames)
	f.Egress = egressFromWire(a.Egress)
	for _, v := range a.Volumes {
		n, _ := v["name"].(string)
		path, _ := v["container_path"].(string)
		if n != "" && path != "" {
			if f.Volumes == nil {
				f.Volumes = map[string]string{}
			}
			f.Volumes[n] = path
		}
	}
	for k, v := range a.VaultEnv {
		if ref := wireSecretRef(v); ref != "" {
			if f.SecretRefs == nil {
				f.SecretRefs = map[string]string{}
			}
			f.SecretRefs[k] = ref
		}
	}
	if len(a.DatabaseEnv) > 0 {
		f.Connections = make(map[string]string, len(a.DatabaseEnv))
		for k, ref := range a.DatabaseEnv {
			f.Connections[k] = ref.Database + "." + ref.Field
		}
	}
	if a.Hooks != nil && (a.Hooks.PreDeploy != "" || a.Hooks.PostDeploy != "") {
		f.Hooks = &hookFields{PreDeploy: a.Hooks.PreDeploy, PostDeploy: a.Hooks.PostDeploy}
	}
	return f
}

func nonEmptyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

// unsupportedApp lists live settings apply cannot express, so an export
// or update can warn instead of silently dropping them.
func unsupportedApp(a wireApp) []string {
	var out []string
	if len(a.BindMounts) > 0 {
		out = append(out, "bind mounts")
	}
	if a.Resources != nil && hasUnmanagedLimits(a.Resources) {
		out = append(out, "shm size, disk and network limits")
	}
	if a.Health != nil && (a.Health.SelfHealOff || a.Health.SelfHealOn) {
		out = append(out, "self-heal choice")
	}
	return out
}

// wireSecretRef renders a live vault_env entry as secret:// text, or as a Vault reference when it has no connection.
func wireSecretRef(v map[string]any) string {
	conn, _ := v["conn"].(string)
	path, _ := v["path"].(string)
	key, _ := v["key"].(string)
	if conn == "" {
		if path == "" || key == "" {
			return ""
		}
		return vaultRefPrefix + path + "#" + key
	}
	n, _ := v["version"].(float64)
	return secretsource.Ref{Conn: conn, Path: path, Key: key, Version: int(n)}.String()
}
