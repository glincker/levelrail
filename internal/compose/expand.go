package compose

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ExpandBuildService parses the compose file at svc.Build.Path (relative
// to sourceDir) and returns one spec.Service per compose service, plus a
// warning for each healthcheck left untranslated.
func ExpandBuildService(svc spec.Service, sourceDir string, opts ...ExpandOption) (services map[string]spec.Service, warnings []string, err error) {
	var cfg expandConfig
	for _, o := range opts {
		o(&cfg)
	}
	if svc.Build.Type != spec.BuildCompose {
		return nil, nil, fmt.Errorf("compose: expand: build.type is %q, not %q", svc.Build.Type, spec.BuildCompose)
	}

	if !filepath.IsLocal(svc.Build.Path) {
		return nil, nil, fmt.Errorf("compose: build.path %q must be a relative path inside the repository", svc.Build.Path)
	}
	composePath := filepath.Join(sourceDir, svc.Build.Path)
	data, err := os.ReadFile(composePath) //nolint:gosec // build.path is checked with filepath.IsLocal above
	if err != nil {
		return nil, nil, fmt.Errorf("compose: read %q: %w", svc.Build.Path, err)
	}

	f, err := Parse(data)
	if err != nil {
		return nil, nil, err
	}
	f.PublicURL = cfg.urlFor
	if cfg.runtimeDomains != nil {
		var webKeys []string
		for _, key := range sortedServiceNames(f) {
			if len(f.Services[key].Ports) > 0 {
				webKeys = append(webKeys, key)
			}
		}
		f.RuntimeDomains = cfg.runtimeDomains(webKeys)
	}
	if err := f.ResolveEnvFiles(sourceDir, filepath.Dir(svc.Build.Path)); err != nil {
		return nil, nil, err
	}
	if err := f.ValidateForBuild(); err != nil {
		return nil, nil, err
	}

	// composeDir is the directory a compose service's own build.context
	// is relative to, per Compose's own semantics: the compose file's
	// own directory, not sourceDir (the outer git checkout root), so a
	// compose file that isn't at the repo root (e.g.
	// services/api/docker-compose.yml) still resolves its services'
	// build contexts correctly.
	composeDir := filepath.Dir(svc.Build.Path)

	out := make(map[string]spec.Service, len(f.Services))
	for _, key := range sortedServiceNames(f) {
		csvc := f.Services[key]
		expanded, svcWarnings, err := toSpecService(f, key, csvc, composeDir, &cfg)
		if err != nil {
			return nil, nil, err
		}
		warnings = append(warnings, svcWarnings...)
		out[key] = expanded
	}
	if applied, _ := f.appliedNetworks(); len(applied) > 0 {
		warnings = append(warnings, "networks: subnets, aliases and static addresses are not applied to a compose build; service names still resolve")
	}
	return out, warnings, nil
}

// toSpecService converts one compose.Service, already validated by
// ValidateForBuild, into the spec.Service ExpandBuildService returns
// for it, plus warnings (an untranslated healthcheck:, or a domain
// variable with no domain assigned).
func toSpecService(f *File, key string, csvc Service, composeDir string, cfg *expandConfig) (spec.Service, []string, error) {
	domain := f.Domains[key]
	env, secretKeys, warnings, err := cfg.resolveEnv(f, key, csvc.Environment)
	if err != nil {
		return spec.Service{}, nil, err
	}

	var build spec.Build
	if csvc.Build != nil {
		build = spec.Build{
			Type:          spec.BuildDockerfile,
			BaseDirectory: filepath.Join(composeDir, buildContext(csvc.Build.Context)),
			Path:          csvc.Build.Dockerfile,
		}
	} else {
		build = spec.Build{Type: spec.BuildImage, Image: csvc.Image}
	}

	// csvc.Command is not carried through: spec.Service (app.yaml) has no
	// command field yet, unlike store.DesiredService.Command, which the
	// direct-import path (ToDesiredServices) does populate.
	s := spec.Service{
		Build:     build,
		Labels:    csvc.Labels,
		DependsOn: []string(csvc.DependsOn),
	}
	if domain != "" {
		s.Domains = []string{domain}
	}
	ports, err := servicePorts(csvc)
	if err != nil {
		return spec.Service{}, nil, fmt.Errorf("compose: service %q: %w", key, err)
	}
	s.Replicas, err = replicasForService(csvc, f.InterpVars)
	if err != nil {
		return spec.Service{}, nil, fmt.Errorf("compose: service %q: %w", key, err)
	}
	s.Port = ports.main
	s.HostPort = ports.hostPort
	s.BindAddress = ports.bind
	s.PublishedPorts = ports.published
	if len(env) > 0 {
		s.Env = make(map[string]spec.EnvVar, len(env))
		for k, v := range env {
			if secretKeys[k] {
				// The value lives in encrypted storage, never in the spec.
				s.Env[k] = spec.EnvVar{Secret: true}
				continue
			}
			s.Env[k] = spec.EnvVar{Value: v}
		}
	}
	for _, v := range csvc.Volumes {
		s.Volumes = append(s.Volumes, spec.Volume{Name: v.Name, Path: v.ContainerPath})
	}

	health, warning, err := resolveServiceHealth(key, csvc.Healthcheck, csvc.PlatformProbe, ports.main)
	if err != nil {
		return spec.Service{}, nil, err
	}
	if warning != "" {
		warnings = append(warnings, warning)
	}
	s.Health = health.toSpecHealth()
	if policy, err := spec.ParseRestartPolicy(csvc.Restart); err == nil && store.IsRunToCompletionRestart(policy) {
		s.Restart = policy
	}

	return s, warnings, nil
}

// buildContext defaults an unset build.context (Compose's own rule: a
// bare "build:" with only a dockerfile: field, or a scalar "build: ."
// already sets Context explicitly) to ".", the compose file's own
// directory, matching real Docker Compose's default.
func buildContext(context string) string {
	if context == "" {
		return "."
	}
	return context
}
