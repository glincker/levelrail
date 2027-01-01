package deploy

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ToDesiredService exports toDesiredService for internal/webhook's own
// legacy single-app path (webhook.Handler.beginDeployAttempt), which has
// a static spec.Service from its Config but no store.DesiredService to
// read one back from: it needs the identical spec.Service -> desired
// state translation this package already does for every real deploy, to
// build that attempt's store.DeployAttemptSnapshot.
func ToDesiredService(name, image string, svc spec.Service) (store.DesiredService, error) {
	return toDesiredService(name, image, svc)
}

// toDesiredService translates a build's result into the runtime desired
// state the application controller reconciles against. validateEnv
// already rejected any unresolvable { from: ... } reference (unknown
// database, unsupported field), and any { secret: true } var with no
// checker configured or (if required) no value set, before a build was
// even attempted.
func toDesiredService(name, image string, svc spec.Service) (store.DesiredService, error) {
	svc = svc.WithWebProcess()
	databaseEnv, err := databaseEnvRefs(svc.Env)
	if err != nil {
		return store.DesiredService{}, err
	}

	vaultEnv, err := vaultEnvRefs(svc.Env)
	if err != nil {
		return store.DesiredService{}, err
	}

	d := store.DesiredService{
		Name:        name,
		Image:       image,
		Port:        svc.Port,
		Domains:     svc.Domains,
		Env:         literalEnv(svc.Env),
		SecretEnv:   secretEnvRefs(svc.Env),
		DatabaseEnv: databaseEnv,
		VaultEnv:    vaultEnv,
		// Effective*, not the raw field: svc.Strategy/svc.Replicas can be
		// "" / 0 (unset in app.yaml), and store.DesiredService's own doc
		// comment on these two fields requires them to always be the
		// already-resolved value, matching Resources/Health's own
		// resolve-before-storing shape below.
		Strategy:   svc.EffectiveStrategy(),
		Replicas:   svc.EffectiveReplicas(),
		Labels:     svc.Labels,
		Command:    svc.Command,
		Entrypoint: svc.Entrypoint,
		User:       svc.User,
		WorkingDir: svc.WorkingDir,
		DependsOn:  svc.DependsOn,
	}

	if svc.HostPort != 0 {
		hostPort := svc.HostPort
		d.HostPort = &hostPort
	}
	d.BindAddress = svc.EffectiveBindAddress()
	d.PublishedPorts = svc.PublishedPorts

	if svc.Resources != nil {
		resources, err := toServiceResources(*svc.Resources)
		if err != nil {
			return store.DesiredService{}, fmt.Errorf("resources: %w", err)
		}
		d.Resources = &resources
	}
	if svc.Security != nil && svc.Security.ReadOnlyRootfs != nil {
		if d.Resources == nil {
			d.Resources = &store.ServiceResources{}
		}
		on := *svc.Security.ReadOnlyRootfs
		d.Resources.ReadOnlyRootfs = &on
	}

	applyRuntimeOptions(&d, svc.Runtime)

	if svc.Health != nil {
		health, err := toServiceHealth(*svc.Health)
		if err != nil {
			return store.DesiredService{}, fmt.Errorf("health: %w", err)
		}
		d.Health = &health
	}

	for _, v := range svc.Volumes {
		if v.HostPath != "" {
			d.BindMounts = append(d.BindMounts, store.ServiceBindMount{HostPath: v.HostPath, ContainerPath: v.Path, ReadOnly: v.ReadOnly, RequireMount: v.RequireMount})
			continue
		}
		d.Volumes = append(d.Volumes, store.ServiceVolume{Name: volumeName(name, v.Name), ContainerPath: v.Path})
	}

	policy, err := spec.ParseRestartPolicy(svc.Restart)
	if err != nil {
		return store.DesiredService{}, err
	}
	if store.IsRunToCompletionRestart(policy) {
		if d.Health == nil {
			d.Health = &store.ServiceHealth{}
		}
		d.Health.Restart = policy
	}

	if svc.Hooks != nil {
		d.Hooks = &store.ServiceHooks{PreDeploy: svc.Hooks.PreDeploy, PostDeploy: svc.Hooks.PostDeploy}
	}

	if svc.Egress != nil {
		d.Egress = toServiceEgressPolicy(*svc.Egress)
	}

	d.Tolerations, d.Affinity = placement.EncodeRules(svc.Tolerations, svc.Affinity)
	if svc.DNS != nil {
		d.InternalDNSNames = spec.NormalizeDNSNames(svc.DNS.Names, "")
	}

	d.Files = toServiceFiles(name, svc.Files)
	if svc.EffectiveWorkload() == spec.WorkloadPerNode {
		d.Workload, d.PerNodeDrain = spec.WorkloadPerNode, spec.PerNodeDrainKeep
		if svc.PerNode != nil && svc.PerNode.OnDrain != "" {
			d.PerNodeDrain = svc.PerNode.OnDrain
		}
	}
	d.InitContainers = svc.Init
	d.Sidecars = svc.Sidecars

	return d, nil
}

// toServiceEgressPolicy translates spec.Egress into its storage shape,
// the same field-for-field mirror toServiceHealth/toServiceResources
// already do for their own fields: internal/spec.Validate already
// rejected an unrecognized mode or an empty allow list, so this never
// needs to re-check either.
func toServiceEgressPolicy(e spec.Egress) *store.ServiceEgressPolicy {
	allow := make([]store.ServiceEgressAllow, len(e.Allow))
	for i, a := range e.Allow {
		allow[i] = store.ServiceEgressAllow{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
	}
	return &store.ServiceEgressPolicy{Mode: e.Mode, Allow: allow}
}

// volumeName turns a service's own logical volume name (spec.Volume.Name,
// scoped to that one service, two services can each use "data") into a
// real, globally-unique Docker volume name, mirroring
// internal/reconcile/database's own dataVolumeName convention ("db-" +
// name + "-data") one level up: "app-" + service name + "-" + the
// logical name.
func volumeName(serviceName, logicalName string) string {
	return "app-" + serviceName + "-" + logicalName
}

func literalEnv(env map[string]spec.EnvVar) map[string]string {
	if len(env) == 0 {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if v.Secret || v.From != "" || v.Vault != nil || v.SecretRef != nil {
			continue
		}
		out[k] = v.Value
	}
	return out
}

// vaultEnvRefs lists every { vault: { path, key } } env var into
// store.DesiredService's own VaultEnv shape, the same "declaration
// only, resolved later" split databaseEnvRefs already makes for
// { from: ... }. app.yaml parsing (internal/spec.EnvVar.UnmarshalYAML)
// already rejects a malformed vault block (empty path/key, or vault
// combined with secret/from), so this needs no error return.
func vaultEnvRefs(env map[string]spec.EnvVar) (map[string]store.VaultEnvRef, error) {
	var out map[string]store.VaultEnvRef
	for k, v := range env {
		if v.Vault == nil && v.SecretRef == nil {
			continue
		}
		if out == nil {
			out = make(map[string]store.VaultEnvRef)
		}
		if v.SecretRef != nil {
			conn, path, key, ver, err := v.SecretRef.Parts()
			if err != nil {
				return nil, fmt.Errorf("env var %q: %w", k, err)
			}
			out[k] = store.VaultEnvRef{Conn: conn, Path: path, Key: key, Version: ver, Unvetted: true}
			continue
		}
		out[k] = store.VaultEnvRef{Path: v.Vault.Path, Key: v.Vault.Key, Unvetted: true}
	}
	return out, nil
}

// parseFromRef parses app.yaml's { from: "<database>.<field>" } env var
// syntax (internal/spec.EnvVar.From) into a database name and field.
//
// The doc'd three-segment form ("postgres.main.url",
// docs/app-spec-reference.md) is also accepted: everything before the
// last two segments is an optional, unchecked engine-name hint, dropped
// here rather than validated against the database's real engine, so a
// display-convention rename never breaks an existing app.yaml. The last
// two segments are always "<database>.<field>".
func parseFromRef(from string) (dbName, field string, err error) {
	parts := strings.Split(from, ".")
	if len(parts) < 2 {
		return "", "", fmt.Errorf("from %q must be \"<database>.<field>\"", from)
	}
	field = parts[len(parts)-1]
	dbName = parts[len(parts)-2]
	if dbName == "" || field == "" {
		return "", "", fmt.Errorf("from %q must be \"<database>.<field>\"", from)
	}
	return dbName, field, nil
}

// DatabaseRefs lists the distinct database names the services' { from: ... }
// env vars point at, so a caller can authorize each before accepting a spec.
func DatabaseRefs(services map[string]spec.Service) []string {
	seen := map[string]bool{}
	var out []string
	for _, svc := range services {
		for _, v := range svc.Env {
			if v.From == "" {
				continue
			}
			if name, _, err := parseFromRef(v.From); err == nil && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// databaseEnvRefs parses every { from: ... } env var into
// store.DesiredService's own DatabaseEnv shape, the same
// "declaration only, resolved later" split secretEnvNames already makes
// for { secret: true }.
func databaseEnvRefs(env map[string]spec.EnvVar) (map[string]store.DatabaseEnvRef, error) {
	var out map[string]store.DatabaseEnvRef
	for k, v := range env {
		if v.From == "" {
			continue
		}
		dbName, field, err := parseFromRef(v.From)
		if err != nil {
			return nil, fmt.Errorf("env var %q: %w", k, err)
		}
		if out == nil {
			out = make(map[string]store.DatabaseEnvRef)
		}
		out[k] = store.DatabaseEnvRef{Database: dbName, Field: field}
	}
	return out, nil
}

// secretEnvRefs lists the env vars declared { secret: true }, carrying
// no value: store.DesiredService.SecretEnv is names (plus the Required
// flag) only, the application controller resolves each one's actual
// value from internal/secrets immediately before container creation.
// Required carries straight through from app.yaml's own { required:
// true } so a later build-triggered redeploy reconstructed from this
// stored state (internal/api/builds.go's specServiceFromDesired) can
// enforce it exactly as validateEnv already does here.
func secretEnvRefs(env map[string]spec.EnvVar) []store.SecretEnvRef {
	var refs []store.SecretEnvRef
	for k, v := range env {
		if v.Secret {
			refs = append(refs, store.SecretEnvRef{Name: k, Required: v.Required})
		}
	}
	return refs
}

func toServiceResources(r spec.Resources) (store.ServiceResources, error) {
	var out store.ServiceResources
	if r.Memory != "" {
		bytes, err := parseMemoryBytes(r.Memory)
		if err != nil {
			return out, err
		}
		out.MemoryBytes = bytes
	}
	if r.CPU != 0 {
		out.NanoCPUs = int64(r.CPU * 1e9)
	}
	if r.SwapMemory != "" {
		bytes, err := parseMemoryBytes(r.SwapMemory)
		if err != nil {
			return out, err
		}
		// Docker's MemorySwap is memory+swap combined, not swap on top of
		// memory (see store.ServiceResources.SwapMemoryBytes's own doc
		// comment), so a value below the memory limit is nonsensical: it
		// would otherwise surface as a raw Docker API rejection at
		// container-create time instead of here.
		if bytes < out.MemoryBytes {
			return out, fmt.Errorf("resources.swapMemory (%s) must be at least resources.memory (%s): it is memory+swap combined, not swap alone", r.SwapMemory, r.Memory)
		}
		out.SwapMemoryBytes = bytes
	}
	if req := r.Requests; req != nil {
		if req.Memory != "" {
			bytes, err := parseMemoryBytes(req.Memory)
			if err != nil {
				return out, fmt.Errorf("requests: %w", err)
			}
			out.RequestMemoryBytes = bytes
		}
		out.RequestNanoCPUs = int64(req.CPU * 1e9)
	}
	out.CPUSetCPUs = r.CPUSet
	if r.GPU != nil && r.GPU.Requested() {
		out.GPU = &store.ServiceGPU{Count: r.GPU.Count, DeviceIDs: r.GPU.Devices}
	}
	return out, nil
}

// parseMemoryBytes parses app.yaml's "512Mi"/"1Gi" shape (internal/spec's
// JSON Schema already enforces this pattern for anything that went
// through spec.Parse, but this package's own Request takes a bare
// spec.Service a caller could construct by hand, so this stays a real
// check, not a redundant one).
func parseMemoryBytes(s string) (int64, error) {
	digits := 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits == len(s) {
		return 0, fmt.Errorf("invalid memory value %q, want a number followed by Mi or Gi", s)
	}

	num, err := strconv.ParseInt(s[:digits], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid memory value %q: %w", s, err)
	}

	switch unit := s[digits:]; unit {
	case "Mi":
		return num * 1024 * 1024, nil
	case "Gi":
		return num * 1024 * 1024 * 1024, nil
	default:
		return 0, fmt.Errorf("invalid memory unit %q in %q, want Mi or Gi", unit, s)
	}
}

func toServiceHealth(h spec.Health) (store.ServiceHealth, error) {
	var out store.ServiceHealth
	if h.Readiness != nil {
		p, err := toServiceProbe(*h.Readiness)
		if err != nil {
			return out, fmt.Errorf("readiness: %w", err)
		}
		out.Readiness = &p
	}
	if h.Liveness != nil {
		p, err := toServiceProbe(*h.Liveness)
		if err != nil {
			return out, fmt.Errorf("liveness: %w", err)
		}
		out.Liveness = &p
	}
	if h.Startup != nil {
		p, err := toServiceProbe(*h.Startup)
		if err != nil {
			return out, fmt.Errorf("startup: %w", err)
		}
		out.Startup = &p
	}
	readyTimeout, err := parseDurationOrZero(h.ReadyTimeout)
	if err != nil {
		return out, fmt.Errorf("readyTimeout: %w", err)
	}
	out.ReadyTimeout = readyTimeout
	out.SelfHealOff = h.SelfHeal != nil && !*h.SelfHeal
	out.SelfHealOn = h.SelfHeal != nil && *h.SelfHeal
	return out, nil
}

func toServiceProbe(p spec.Probe) (store.ServiceProbe, error) {
	interval, err := parseDurationOrZero(p.Interval)
	if err != nil {
		return store.ServiceProbe{}, fmt.Errorf("interval: %w", err)
	}
	timeout, err := parseDurationOrZero(p.Timeout)
	if err != nil {
		return store.ServiceProbe{}, fmt.Errorf("timeout: %w", err)
	}
	return store.ServiceProbe{
		Port:            p.Port,
		Path:            p.Path,
		Scheme:          p.Scheme,
		Host:            p.Host,
		Headers:         p.Headers,
		TLSSkipVerify:   p.TLSSkipVerify,
		FollowRedirects: p.FollowRedirects,
		ExpectedStatus:  string(p.ExpectedStatus),
		Exec:            []string(p.Exec),
		TCP:             p.TCP,
		Interval:        interval,
		Timeout:         timeout,
		Failures:        p.Failures,
	}, nil
}

// parseDurationOrZero treats "" as "not specified" rather than an error;
// internal/probe already defaults a zero Interval/Timeout sensibly.
func parseDurationOrZero(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", s, err)
	}
	return d, nil
}

// ErrVolumeNameClaimed means a service's resolved volume name is already held by another service.
var ErrVolumeNameClaimed = fmt.Errorf("deploy: volume name is already claimed by another app")

type serviceLister interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// checkVolumeOwners refuses a service whose resolved volume names collide with
// another app's ("a" with "b-c" and "a-b" with "c" both map to app-a-b-c), so a
// deploy never mounts another app's data. A store that cannot list is skipped.
func checkVolumeOwners(ctx context.Context, st any, d store.DesiredService) error {
	l, ok := st.(serviceLister)
	if !ok || len(d.Volumes) == 0 {
		return nil
	}
	all, err := l.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("check volume owners: %w", err)
	}
	for _, v := range d.Volumes {
		if other, clash := store.ServiceVolumeOwnerConflictInApp(all, d.Name, d.AppID, v.Name); clash {
			return fmt.Errorf("%w: %q is also held by app %q, rename one of the volumes", ErrVolumeNameClaimed, v.Name, other)
		}
	}
	return nil
}

// keepVettedRefs clears the Unvetted mark on a reference identical to one already stored and
// vetted, so a redeploy of a root-bound reference keeps working. The deploy pipeline has no actor.
func (p *Pipeline) keepVettedRefs(ctx context.Context, d *store.DesiredService) {
	g, ok := p.store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	})
	if !ok {
		return
	}
	prev, err := g.GetDesiredService(ctx, d.Name)
	if err != nil || prev == nil {
		return
	}
	for k, r := range d.VaultEnv {
		old, found := prev.VaultEnv[k]
		if r.Unvetted && found && !old.Unvetted && old.Conn == r.Conn && old.Path == r.Path && old.Key == r.Key && old.Version == r.Version {
			r.Unvetted = false
			d.VaultEnv[k] = r
		}
	}
}
