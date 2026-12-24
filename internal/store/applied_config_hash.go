package store

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"strconv"
)

const appliedHashLen = 10

// Applied field names compared between desired state and a container's
// creation-time snapshot.
const (
	AppliedFieldPort       = "port"
	AppliedFieldCommand    = "command"
	AppliedFieldEntrypoint = "entrypoint"
	AppliedFieldUser       = "user"
	AppliedFieldWorkingDir = "working_dir"
	AppliedFieldRuntime    = "runtime"
	AppliedFieldLabels     = "labels"
	AppliedFieldHostPort   = "host_port"
	AppliedFieldBindAddr   = "bind_address"
	// AppliedFieldDatabaseEnv hashes the database links: they resolve to env
	// at container create, so a new link is pending until a restart.
	AppliedFieldDatabaseEnv = "database_env"
	// AppliedFieldVolumes hashes the named volume mounts, which are fixed at
	// container create.
	AppliedFieldVolumes = "volumes"
	// AppliedFieldBindMounts and AppliedFieldPublishedPorts hash the host
	// directories and extra host ports, also fixed at container create.
	AppliedFieldBindMounts     = "bind_mounts"
	AppliedFieldPublishedPorts = "published_ports"
	// AppliedFieldSecretKeys lists, comma-joined, which env keys were
	// secret-backed; informational, never diffed as a setting.
	AppliedFieldSecretKeys = "secret_keys"
	// AppliedFieldUnknown is the value of a field nobody can vouch for. It matches no hash, so the field is pending.
	AppliedFieldUnknown = "unknown"
)

// HashEnvValue is the short, service-scoped digest of one env value kept in
// an AppliedConfig. It is truncated so it can detect a change but not be
// used to recover a value.
func HashEnvValue(serviceName, key, value string) string {
	sum := sha256.Sum256([]byte(serviceName + "\x00" + key + "\x00" + value))
	return hex.EncodeToString(sum[:])[:appliedHashLen]
}

// AppEnvHashes hashes the env an app itself owns: literal values overlaid by
// resolved secret values (which win, matching the container's own merge).
func AppEnvHashes(serviceName string, literal, secretValues map[string]string) map[string]string {
	out := make(map[string]string, len(literal)+len(secretValues))
	for k, v := range literal {
		out[k] = HashEnvValue(serviceName, k, v)
	}
	for k, v := range secretValues {
		out[k] = HashEnvValue(serviceName, k, v)
	}
	return out
}

// VaultEnvHashes hashes each external secret reference (never its value) per
// env var, so adding, changing or removing a reference reads as env drift.
func VaultEnvHashes(serviceName string, refs map[string]VaultEnvRef) map[string]string {
	out := make(map[string]string, len(refs))
	for k, r := range refs {
		text := r.SecretRef()
		if text == "" {
			text = "legacy:" + r.Path + "#" + r.Key
		}
		out[k] = HashEnvValue(serviceName, k, "vault:"+text)
	}
	return out
}

// AppliedFields summarizes the scalar settings baked into a container at
// creation. Resources and health are applied live, so they are not here.
func AppliedFields(svc DesiredService) map[string]string {
	fields := map[string]string{
		AppliedFieldPort:        strconv.Itoa(svc.Port),
		AppliedFieldCommand:     shortJSONHash(svc.Command),
		AppliedFieldEntrypoint:  shortJSONHash(svc.Entrypoint),
		AppliedFieldUser:        shortJSONHash(svc.User),
		AppliedFieldWorkingDir:  shortJSONHash(svc.WorkingDir),
		AppliedFieldLabels:      shortJSONHash(sortedLabels(svc.Labels)),
		AppliedFieldHostPort:    hostPortField(svc.HostPort),
		AppliedFieldBindAddr:    svc.BindAddress,
		AppliedFieldDatabaseEnv: shortJSONHash(svc.DatabaseEnv),
		AppliedFieldVolumes:     shortJSONHash(svc.Volumes),
		AppliedFieldFiles:       filesAppliedHash(svc.Files),
	}
	maps.Copy(fields, AppliedMountPortFields(svc))
	// Only present when set, so apps without runtime options hash exactly as before.
	if svc.Runtime != nil {
		fields[AppliedFieldRuntime] = shortJSONHash(svc.Runtime)
	}
	return fields
}

// AppliedMountPortFields is the part of AppliedFields that snapshots from
// before these fields lack, see BackfillAppliedFields.
func AppliedMountPortFields(svc DesiredService) map[string]string {
	return map[string]string{
		AppliedFieldBindMounts:     shortJSONHash(appliedBindMounts(svc.BindMounts)),
		AppliedFieldPublishedPorts: shortJSONHash(appliedPublishedPorts(svc.PublishedPorts, svc.BindAddress)),
	}
}

// appliedBindMounts ignores order and RequireMount, which is a check before
// start and not part of the container.
func appliedBindMounts(mounts []ServiceBindMount) []ServiceBindMount {
	out := make([]ServiceBindMount, 0, len(mounts))
	for _, m := range mounts {
		m.RequireMount = false
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b ServiceBindMount) int {
		return cmp.Or(cmp.Compare(a.ContainerPath, b.ContainerPath), cmp.Compare(a.HostPath, b.HostPath))
	})
	return out
}

// appliedPublishedPorts resolves each port's defaults the way container
// create does, so spelling out a default is not a change.
func appliedPublishedPorts(ports []PublishedPort, bindAddress string) []PublishedPort {
	out := make([]PublishedPort, 0, len(ports))
	for _, p := range ports {
		p.Protocol, p.Bind = p.EffectiveProtocol(), p.EffectiveBind(bindAddress)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b PublishedPort) int {
		return cmp.Or(cmp.Compare(a.ContainerPort, b.ContainerPort), cmp.Compare(a.HostPort, b.HostPort),
			cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Bind, b.Bind))
	})
	return out
}

func hostPortField(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

type labelPair struct{ K, V string }

func sortedLabels(m map[string]string) []labelPair {
	pairs := make([]labelPair, 0, len(m))
	for k, v := range m {
		pairs = append(pairs, labelPair{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].K < pairs[j].K })
	return pairs
}

func shortJSONHash(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:appliedHashLen]
}

// AppliedDrift is what differs between desired state and a snapshot.
type AppliedDrift struct {
	EnvKeys    []string
	ConfigKeys []string
}

// DiffApplied compares the desired app-owned env hashes and fields with a
// snapshot. Keys are sorted. A key only in desired is added, only in the
// snapshot is removed, and differing hashes is changed; all report as env
// keys. Fields that differ report by name.
func DiffApplied(applied *AppliedConfig, wantEnv, wantFields map[string]string) AppliedDrift {
	var drift AppliedDrift
	for k, h := range wantEnv {
		if applied.EnvHashes[k] != h {
			drift.EnvKeys = append(drift.EnvKeys, k)
		}
	}
	for k := range applied.EnvHashes {
		if _, ok := wantEnv[k]; !ok {
			drift.EnvKeys = append(drift.EnvKeys, k)
		}
	}
	for k, v := range wantFields {
		if k == AppliedFieldSecretKeys {
			continue
		}
		if prev, ok := applied.Fields[k]; ok && prev != v {
			drift.ConfigKeys = append(drift.ConfigKeys, k)
		}
	}
	sort.Strings(drift.EnvKeys)
	sort.Strings(drift.ConfigKeys)
	return drift
}
