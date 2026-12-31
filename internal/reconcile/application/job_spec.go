package application

import (
	"context"
	"fmt"
	"regexp"
	"sort"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// JobSpec is a one-off container spec derived from a service, plus the
// resolved values a job's captured output must never contain.
type JobSpec struct {
	Spec         docker.ContainerSpec
	SecretValues []string
}

// jobSecretKey flags env keys whose values are redacted from job output even
// when they did not come through the secret store.
var jobSecretKey = regexp.MustCompile(`(?i)(pass(word|wd)?|secret|token|api_?key|private_?key|credential|dsn|auth)`)

const minRedactedLen = 4

// BuildJobSpec returns the container spec for running command once in a
// fresh container of desired's image: the same resolved env, volumes,
// network, DNS, hosts and registry auth the service itself gets, without
// its published ports, labels or restart behavior. command is the exact
// argv (the image entrypoint is replaced), the same contract as exec mode.
func (c *Controller) BuildJobSpec(ctx context.Context, desired *store.DesiredService, name string, command []string, res *docker.Resources) (JobSpec, error) {
	return c.buildJobSpec(ctx, desired, desired.Image, name, command, res)
}

// buildJobSpec takes releaseImage apart from desired.Image, so an init container
// with its own image still reports the app's release.
func (c *Controller) buildJobSpec(ctx context.Context, desired *store.DesiredService, releaseImage, name string, command []string, res *docker.Resources) (JobSpec, error) {
	if len(command) == 0 {
		return JobSpec{}, fmt.Errorf("build job spec: command is required")
	}
	built, err := c.buildContainerSpec(ctx, desired, name, command, res)
	if err != nil {
		return JobSpec{}, err
	}
	built.Spec.Env = c.withSystemEnv(ctx, desired, releaseImage, built.Spec.Env)
	return built, nil
}

// buildContainerSpec is BuildJobSpec with an optional command: empty keeps
// the image's own entrypoint, as a sidecar running its own image needs.
func (c *Controller) buildContainerSpec(ctx context.Context, desired *store.DesiredService, name string, command []string, res *docker.Resources) (JobSpec, error) {
	env, err := c.resolveEnv(ctx, desired)
	if err != nil {
		return JobSpec{}, fmt.Errorf("resolve env: %w", err)
	}
	for _, v := range desired.Volumes {
		if err := docker.EnsureVolumeFor(ctx, c.runtime, v.Name, volumeOwnerFor(desired, v)); err != nil {
			return JobSpec{}, fmt.Errorf("ensure volume %q: %w", v.Name, err)
		}
	}
	spec, err := toContainerSpec(name, desired)
	if err != nil {
		return JobSpec{}, fmt.Errorf("container spec: %w", err)
	}
	shareMounts, err := c.ensureShares(ctx, desired)
	if err != nil {
		return JobSpec{}, err
	}
	spec.Volumes = append(spec.Volumes, shareMounts...)
	// A user-chosen command must never run with a service's template grants.
	spec.CapAdd = nil
	spec.NoNewPrivilegesOff = false
	spec.Ports = nil
	spec.GPU = nil
	spec.Labels = nil
	spec.Env = env
	if len(command) > 0 {
		spec.Entrypoint = []string{command[0]}
		spec.Command = append([]string(nil), command[1:]...)
	} else {
		spec.Entrypoint, spec.Command = nil, nil
	}
	spec.ForcePull = false
	if c.instanceID != "" {
		spec.Labels = mergeLabel(spec.Labels, appspec.InstanceLabelKey, c.instanceID)
	}
	spec.Labels = mergeLabel(spec.Labels, appspec.AppLabelKey, appLabelValue(desired))
	if desired.Incarnation != "" {
		spec.Labels = mergeLabel(spec.Labels, appspec.IncarnationLabelKey, desired.Incarnation)
	}
	if res != nil {
		merged := docker.Resources{}
		if spec.Resources != nil {
			merged = *spec.Resources
		}
		if res.MemoryBytes > 0 {
			merged.MemoryBytes = res.MemoryBytes
		}
		if res.NanoCPUs > 0 {
			merged.NanoCPUs = res.NanoCPUs
		}
		spec.Resources = &merged
	}
	auth, err := c.registryAuthForService(ctx, desired)
	if err != nil {
		return JobSpec{}, fmt.Errorf("resolve registry credential: %w", err)
	}
	spec.RegistryAuth = auth
	if mesh := c.meshDNSFor(desired.NodeID); len(mesh) > 0 {
		spec.DNS = mesh
	}
	if spec.ExtraHosts, err = c.databaseExtraHosts(ctx, desired); err != nil {
		return JobSpec{}, fmt.Errorf("database mesh hosts: %w", err)
	}
	if desired.AppID != "" {
		if err := c.ensureAppNetwork(ctx, desired); err != nil {
			return JobSpec{}, err
		}
		spec.Network = &docker.NetworkAttachment{Name: NetworkName(c.networkPrefix, desired.AppID)}
		if err := c.connectReferencedDatabases(ctx, desired, NetworkName(c.networkPrefix, desired.AppID)); err != nil {
			return JobSpec{}, err
		}
	}
	if err := c.applySecretFiles(desired, &spec); err != nil {
		return JobSpec{}, err
	}
	return JobSpec{Spec: spec, SecretValues: jobSecretValues(desired, env)}, nil
}

// JobSecretValues resolves the service's env and returns only the values to
// redact, for exec-mode runs that build no container spec.
func (c *Controller) JobSecretValues(ctx context.Context, desired *store.DesiredService) ([]string, error) {
	env, err := c.resolveEnv(ctx, desired)
	if err != nil {
		return nil, fmt.Errorf("resolve env: %w", err)
	}
	return jobSecretValues(desired, env), nil
}

func jobSecretValues(desired *store.DesiredService, env map[string]string) []string {
	keys := map[string]bool{}
	for _, s := range desired.SecretEnv {
		keys[s.Name] = true
	}
	for k := range desired.VaultEnv {
		keys[k] = true
	}
	for k := range desired.DatabaseEnv {
		keys[k] = true
	}
	seen := map[string]bool{}
	var out []string
	for k, v := range env {
		if len(v) < minRedactedLen || seen[v] {
			continue
		}
		if keys[k] || jobSecretKey.MatchString(k) {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}
