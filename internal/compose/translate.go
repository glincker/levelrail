package compose

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ToDesiredServices translates f into one store.DesiredService per
// compose service, named "<appName>-<serviceKey>" and linked to
// appName as their AppID (matching the naming convention
// internal/deploy's own multi-service fan-out uses). Runs Validate
// first, so a caller only needs to call this one function.
//
// warnings carries one message per service whose healthcheck: could not
// be translated (see resolveHealthcheck), for the caller to surface.
//
// A bind-mount volumes: entry (compose.go's own doc comment) becomes a
// store.ServiceBindMount, not a store.ServiceVolume: the caller must
// require AbilityRoot before persisting a result carrying any
// BindMounts, this package has no notion of a caller's abilities.
func ToDesiredServices(appName string, f *File) (services []store.DesiredService, warnings []string, err error) {
	if err := f.Validate(); err != nil {
		return nil, nil, err
	}

	names := sortedServiceNames(f)
	networks, _ := f.appliedNetworks() // Validate already returned its errors.
	shared, sharedWarns := sharedNamedVolumes(f, names)
	warnings = append(warnings, sharedWarns...)
	out := make([]store.DesiredService, 0, len(names))
	for _, key := range names {
		svc := f.Services[key]
		if err := spec.ValidateLabels(svc.Labels); err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		// Fail instead of falling back: the image default is often root.
		if err := spec.ValidateUser(svc.User); err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		if err := spec.ValidateWorkingDir(svc.WorkingDir); err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		pullPolicy, err := normalizePullPolicy(svc.PullPolicy)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}

		d := store.DesiredService{
			Name:             appName + "-" + key,
			AppID:            appName,
			Image:            svc.Image,
			Env:              map[string]string(svc.Environment),
			Labels:           svc.Labels,
			Command:          svc.Command,
			Entrypoint:       svc.Entrypoint,
			User:             svc.User,
			WorkingDir:       svc.WorkingDir,
			PullPolicy:       pullPolicy,
			DependsOn:        []string(svc.DependsOn),
			DependsOnHealthy: svc.DependsOnHealthy,
			Strategy:         svc.Strategy,
		}
		rt, rtWarns, err := runtimeFromService(svc, networks[key])
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		for _, w := range rtWarns {
			warnings = append(warnings, fmt.Sprintf("service %q: %s", key, w))
		}
		d.Runtime = rt
		// Validate already limited cap_add to the approved grants; the filter only matters when ungranted caps are dropped.
		d.GrantedCaps = append(grantedCaps(svc.HostAccess.CapAdd, f.CapGrants[key]), hostGrantTokens(svc, f.CapGrants[key])...)
		gpu, err := gpuFromDeploy(svc.Deploy)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		if gpu != nil {
			d.Resources = &store.ServiceResources{GPU: gpu}
		}
		mem, nano, err := limitsForService(svc)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		applyLimits(&d, mem, nano)
		for _, w := range applyCPUSet(&d, svc.CPUSet) {
			warnings = append(warnings, fmt.Sprintf("service %q: %s", key, w))
		}
		if err := applyShmSize(&d, svc.ShmSize); err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		store.ApplyRuntimeOptions(&d, d.Runtime)
		replicas, err := replicasForService(svc, f.InterpVars)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		d.Replicas = replicas
		if written, ok := unresolvedPort(svc.Ports); ok && svc.chosen == nil {
			return nil, nil, fmt.Errorf("service %q: ports: %q needs a variable that is not set, add it or a default such as ${PORT:-8080}", key, written)
		}
		ports, err := servicePorts(svc)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		d.Port = ports.main
		d.PublishedPorts = ports.published
		if ports.hostPort != 0 {
			d.HostPort = &ports.hostPort
		}
		d.BindAddress = ports.bind
		if domain := f.Domains[key]; domain != "" {
			d.Domains = []string{domain}
		}
		for _, cf := range svc.Files {
			d.Files = append(d.Files, store.ServiceFile{Path: cf.Path, Mode: cf.Mode, Secret: cf.Secret, NoExpand: cf.NoExpand, Content: cf.Content, Hash: store.FileContentHash(d.Name, cf.Path, cf.Content)})
		}
		for _, v := range svc.Volumes {
			if v.HostPath != "" && socketGrantCovers(f, key, v) {
				// The real socket is never stored; the reconciler mounts the grant's own.
				if p, ok := dockerguard.ProfileFromCaps(f.CapGrants[key]); ok {
					d.GrantedCaps = append(d.GrantedCaps, dockerguard.GrantCap(p))
				}
				continue
			}
			if v.HostPath != "" {
				d.BindMounts = append(d.BindMounts, store.ServiceBindMount{
					HostPath:      v.HostPath,
					ContainerPath: v.ContainerPath,
					ReadOnly:      v.ReadOnly,
					RequireMount:  slices.Contains(svc.RequireMount, v.HostPath),
				})
				continue
			}
			sv := store.ServiceVolume{
				Name:          volumeName(appName, key, v.Name),
				ContainerPath: v.ContainerPath,
				ReadOnly:      v.ReadOnly,
			}
			if owner, ok := shared[v.Name]; ok {
				sv.Name = volumeName(appName, owner, v.Name)
				if owner != key {
					sv.Owner = appName + "-" + owner
				}
			}
			d.Volumes = append(d.Volumes, sv)
		}

		health, warning, err := resolveServiceHealth(key, svc.Healthcheck, svc.PlatformProbe, ports.main)
		if err != nil {
			return nil, nil, err
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
		d.Health = health.toStoreHealth()
		if policy, err := spec.ParseRestartPolicy(svc.Restart); err == nil && store.IsRunToCompletionRestart(policy) {
			if d.Health == nil {
				d.Health = &store.ServiceHealth{}
			}
			d.Health.Restart = policy
		}
		if len(svc.DependsOnCompleted) > 0 {
			if d.Health == nil {
				d.Health = &store.ServiceHealth{}
			}
			d.Health.DependsOnCompleted = svc.DependsOnCompleted
		}

		out = append(out, d)
	}
	return out, warnings, nil
}

// splitPorts keeps the first tcp port as the routed one (as before UDP
// existed) and returns every udp port as a direct host publish, which
// needs an explicit host port: a random one is unusable for UDP clients.
// A tcp port listed in publishTCP is published the same way with a private
// bind and is never the routed port; unlisted extra tcp ports stay dropped.
func splitPorts(ports []Port, publishTCP []int) (int, []spec.PublishedPort, error) {
	main := 0
	var published []spec.PublishedPort
	listed := make(map[int]bool, len(publishTCP))
	for _, cp := range publishTCP {
		listed[cp] = true
	}
	for _, p := range ports {
		// Still waiting for its variable.
		if p.ContainerPort == 0 {
			continue
		}
		if p.Protocol != spec.PortProtocolUDP {
			if listed[p.ContainerPort] {
				if p.HostPort == 0 {
					return 0, nil, fmt.Errorf("%w: x-levelrail-published-ports: tcp port %d needs a host port, for example \"%d:%d\"", spec.ErrInvalidPublishedPort, p.ContainerPort, p.ContainerPort, p.ContainerPort)
				}
				delete(listed, p.ContainerPort)
				published = append(published, spec.PublishedPort{ContainerPort: p.ContainerPort, HostPort: p.HostPort, Protocol: spec.PortProtocolTCP, Bind: spec.PortBindPrivate})
				continue
			}
			if main == 0 {
				main = p.ContainerPort
			}
			continue
		}
		published = append(published, spec.PublishedPort{ContainerPort: p.ContainerPort, HostPort: p.HostPort, Protocol: spec.PortProtocolUDP})
	}
	for _, cp := range publishTCP {
		if listed[cp] {
			return 0, nil, fmt.Errorf("%w: x-levelrail-published-ports: %d is not a tcp port declared in ports", spec.ErrInvalidPublishedPort, cp)
		}
	}
	if err := spec.ValidatePublishedPorts(published); err != nil {
		return 0, nil, err
	}
	return main, published, nil
}

// sharedNamedVolumes maps each volume marked x-levelrail-shared and referenced by several services to
// the first service key (sorted), whose per-service name every user then mounts,
// as compose does. Replicated services and services pinned to different nodes
// keep per-service volumes, since one volume cannot be shared across instances
// or hosts; the node case adds a warning.
func sharedNamedVolumes(f *File, names []string) (map[string]string, []string) {
	users := map[string][]string{}
	for _, key := range names {
		seen := map[string]bool{}
		for _, v := range f.Services[key].Volumes {
			if v.HostPath != "" || v.Name == "" || seen[v.Name] || !f.SharedVolumes[v.Name] {
				continue
			}
			seen[v.Name] = true
			users[v.Name] = append(users[v.Name], key)
		}
	}
	shared := map[string]string{}
	var warns []string
	volNames := make([]string, 0, len(users))
	for vol := range users {
		volNames = append(volNames, vol)
	}
	sort.Strings(volNames)
	for _, vol := range volNames {
		keys := users[vol]
		if len(keys) < 2 {
			continue
		}
		ok := true
		for _, k := range keys {
			svc := f.Services[k]
			if r, err := replicasForService(svc, f.InterpVars); err != nil || r > 1 {
				ok = false
				break
			}
			if svc.Node != f.Services[keys[0]].Node {
				ok = false
				warns = append(warns, fmt.Sprintf("volume %q is used by services pinned to different nodes, so each service keeps its own copy", vol))
				break
			}
		}
		if ok {
			shared[vol] = keys[0]
		}
	}
	return shared, warns
}

// volumeName gives a compose service's own logical volume name a
// platform-prefixed, globally-unique Docker volume name, mirroring
// internal/deploy's own volumeName convention one level up (app +
// service scoped, since two compose files can each declare a "data"
// volume).
func volumeName(appName, serviceKey, logicalName string) string {
	return "app-" + appName + "-" + serviceKey + "-" + logicalName
}

// grantedCaps normalizes the validated cap_add of one service into the stored record.
// hostGrantTokens keeps the host network and device tokens the service actually uses and holds a grant for.
func hostGrantTokens(svc Service, granted []string) []string {
	var out []string
	if strings.EqualFold(strings.TrimSpace(svc.HostAccess.NetworkMode), "host") && dockerguard.HasHostNetworkGrant(granted) {
		out = append(out, dockerguard.HostNetworkGrantCap)
	}
	held := dockerguard.DevicesFromCaps(granted)
	for _, p := range DevicePaths(svc.HostAccess.Devices) {
		if slices.Contains(held, p) {
			out = append(out, dockerguard.DeviceGrantCap(p))
		}
	}
	return out
}

func grantedCaps(capAdd, granted []string) []string {
	if len(capAdd) == 0 {
		return nil
	}
	out := make([]string, 0, len(capAdd))
	for _, c := range capAdd {
		n := spec.NormalizeCap(c)
		if capInSet(n, granted) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return slices.Compact(out)
}
