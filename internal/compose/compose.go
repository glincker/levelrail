// Package compose parses a Docker Compose file into Levelrail's own
// desired-state model, in two shapes depending on the caller. The
// direct-import path (ToDesiredServices, via Validate) is deliberately.
package compose

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/spec"
	"gopkg.in/yaml.v3"
)

// File is a parsed compose.yaml.
type File struct {
	Version  string
	Services map[string]Service
	// dollarEscaped marks services whose argv held a "$$" escape, for Notices.
	dollarEscaped map[string]bool
	// literalEnv marks, per service, the env keys read from env_file, which are never interpolated.
	literalEnv map[string]map[string]bool
	// CapGrants lists, per service key, the cap_add values a manifest declared and
	// the caller approved. Never read from YAML; unset means cap_add is rejected.
	CapGrants map[string][]string
	// DropUngrantedCaps drops a Review or Elevated cap_add that CapGrants no longer
	// covers instead of rejecting it, for a rollback to a revision made under older policy.
	DropUngrantedCaps bool
	// TolerateUndeclaredNetworks ignores an undeclared network with a warning, so an app
	// that already runs keeps deploying. The server sets it, never YAML.
	TolerateUndeclaredNetworks bool `yaml:"-"`
	// Domains maps a service key to the real domain it should be
	// reachable at, from the top-level x-levelrail-domains extension
	// (Compose's own reserved x- prefix for tool-specific keys). Used
	// both to set that service's own store.DesiredService.Domains (real
	// ingress routing) and to resolve any ${SERVICE_FQDN_*} reference
	// within that same service's environment (ResolveMagicVars).
	Domains map[string]string
	// SharedVolumes lists top-level volumes marked x-levelrail-shared: true, the only
	// ones mounted as one volume by every service that lists them.
	SharedVolumes map[string]bool
	// RuntimeDomains holds domains assigned after deploy (service key to
	// host). Only SERVICE_FQDN and SERVICE_URL resolution reads it, so a
	// re-render never changes what ToDesiredServices persists.
	RuntimeDomains map[string]string
	// PublicURL renders a SERVICE_URL host with the port clients use; nil
	// means "https://host". SERVICE_FQDN stays the bare host.
	PublicURL func(host string) string
	// Networks lists this file's own top-level networks: names, sorted.
	Networks []string
	networks networkConfig
	// HasSecrets/HasConfigs record whether this file declares a top-level
	// secrets: or configs: block: neither has a translation onto this
	// platform's own env-var/Levelrail-secrets model, so validate rejects
	// either outright (unlike restart:/networks:/depends_on:, which parse
	// and are merely non-blocking Notices) rather than silently dropping
	// values an operator would reasonably expect to reach a container.
	HasSecrets bool
	HasConfigs bool
	// ModelUses lists each service's models: references.
	ModelUses []ModelUse
	// Sourced lists files whose content FillSourced supplies from variables.
	Sourced []SourcedFile
	// Unsupported lists keys that parsed but are not read, so Notices can
	// report them instead of dropping them silently.
	Unsupported []UnsupportedKey
	// InterpVars are the variables ${VAR:-default} forms in env values read
	// (app env and saved env keys); nil means every variable is unset.
	InterpVars map[string]string
	// PromptedValues are install-form values for saved-template command
	// placeholders. Kept apart from InterpVars so no other field can read them.
	PromptedValues map[string]string
	// PromptedSealed reports whether a placeholder already has a sealed value,
	// so a redeploy or rollback needs no new input.
	PromptedSealed func(serviceKey, key string) bool
	// InterpWarnings collects names-only notes about unset variables.
	InterpWarnings []string
	filled         map[FieldRef]Filled
	// bareEnv lists, per service, the environment names written with no value.
	bareEnv map[string][]string
}

// Service is one entry under services:.
type Service struct {
	Image       string
	Build       *rawBuild
	Environment Environment
	Ports       []Port
	// chosen replaces the ports the file implies, set by ApplyChoices.
	chosen      *portPlan
	Volumes     []Volume
	Labels      Labels
	Networks    Networks
	Restart     string
	Healthcheck *Healthcheck
	// DependsOn is depends_on:, enforced by the reconciler as a start-
	// order guarantee (see this file's own doc comment and Notices).
	DependsOn DependsOn
	// Command overrides the image's own default CMD
	// (store.DesiredService.Command), parsed from command:'s own
	// string-or-list union (Command's own UnmarshalYAML in yaml.go): a
	// plain string is shell-wrapped as ["/bin/sh", "-c", "<string>"],
	// matching Compose's own documented behavior for that form.
	Command Command
	// Entrypoint overrides the image's own default ENTRYPOINT
	// (store.DesiredService.Entrypoint), parsed with the same
	// string-or-list union as Command.
	Entrypoint Command
	// User and WorkingDir are user: and working_dir:, validated like app.yaml's.
	User       string
	WorkingDir string
	// PullPolicy is pull_policy:, normalized by normalizePullPolicy into
	// exactly the two states store.DesiredService.PullPolicy
	// distinguishes: PullPolicyAlways forces a fresh pull even when the
	// image is already present locally, empty means today's existing
	// pull-if-absent behavior. Real Compose's other recognized spellings
	// ("missing", "if_not_present", an unset field) all normalize to
	// empty too; "never" and "build" are rejected, see
	// normalizePullPolicy.
	PullPolicy string
	// Deploy carries the GPU device reservation and replicas count
	// (gpu.go).
	Deploy *Deploy
	// Scale is scale:, the short form of deploy.replicas.
	Scale yamlScalarString
	// scaleWritten and restartWritten are the text before variables filled the value: set means
	// never expand it again, and messages quote this, never the value.
	scaleWritten, restartWritten string
	// Secrets/Configs are this service's own secrets:/configs: references
	// (short string form or long {source, target,...} map form, either
	// decodes fine into []any since only their presence matters here),
	// the per-service counterpart to File.HasSecrets/HasConfigs; same
	// rejection reasoning, see validateComposeServices.
	Secrets []any
	Configs []any
	// Files are inline configs: content translated to container files.
	Files []spec.File
	// Profiles gates the service behind compose profiles (ApplyProfiles).
	Profiles []string
	// MemLimit and CPUs are the mem_limit: and cpus: shorthands for a hard cap.
	MemLimit yamlScalarString
	CPUs     yamlScalarString
	// ShmSize is shm_size:, the /dev/shm size Chromium based apps need.
	ShmSize yamlScalarString
	// Allowlisted runtime tuning keys, mapped by runtimeFromService.
	Tmpfs           stringList
	Ulimits         map[string]spec.Ulimit
	Init            *bool
	StopGracePeriod string
	ExtraHosts      hostList
	DNS             stringList
	Sysctls         sysctlMap
	CapDrop         []string
	PidsLimit       int
	Platform        string
	ReadOnly        bool
	HostAccess      HostAccess
	// Strategy is x-levelrail-strategy: a deploy strategy the template needs,
	// such as recreate for an app that locks its state volume. Empty means default.
	Strategy       string
	StrategyReason string
	// PlatformProbe is x-levelrail-healthcheck, see resolveServiceHealth.
	PlatformProbe *spec.PlatformProbe
	// PublishedTCP is x-levelrail-published-ports: tcp container ports from
	// ports: published on their own host port with a private bind, instead
	// of being dropped. The routed web port is the first tcp port not listed.
	PublishedTCP []int
	// Node is x-levelrail-node: where this service should run, as a node name
	// or a key=value label selector. The API resolves it; empty means no pin.
	Node string
	// VolumeOverlap is x-levelrail-volume-overlap: true lets old and new releases overlap on a writable volume.
	VolumeOverlap *bool
	// Keys applied on the local server only, see runtimeFromService.
	StopSignal     string
	TTY            bool
	StdinOpen      bool
	Logging        *rawLogging
	MemReservation yamlScalarString
	CPUShares      yamlScalarString
	CPUSet         yamlScalarString
	// RequireMount is x-levelrail-require-mount, see bindmount.RequireMounted.
	RequireMount stringList
	// DependsOnHealthy lists the DependsOn entries declared with
	// condition: service_healthy, which wait for readiness, not just start.
	DependsOnHealthy []string
	// DependsOnCompleted lists the DependsOn entries declared with
	// condition: service_completed_successfully, which wait for exit 0.
	DependsOnCompleted []string
	// EnvFiles is env_file:, read by ResolveEnvFiles when a checkout exists.
	EnvFiles []EnvFileRef
}

// PullPolicyAlways is pull_policy: always, the only non-default value
// this package supports.
const PullPolicyAlways = "always"

// normalizePullPolicy maps pull_policy:'s recognized spellings onto the
// two states store.DesiredService.PullPolicy actually distinguishes.
// "never" and "build" are rejected outright: neither has a real
// translation onto docker.Client's own pull-if-absent/force-pull model.
func normalizePullPolicy(raw string) (string, error) {
	switch raw {
	case "", "missing", "if_not_present":
		return "", nil
	case PullPolicyAlways:
		return PullPolicyAlways, nil
	default:
		return "", fmt.Errorf("pull_policy: %q is not supported, use %q or leave it unset", raw, PullPolicyAlways)
	}
}

// Volume is one short-form "name:/container/path" entry, either a named
// Docker volume (Name set, HostPath empty) or a bind mount of a real
// host directory (HostPath set, Name empty): exactly one of the two is
// ever set, see Volume.UnmarshalYAML (yaml.go) for how the left side of
// the entry decides which.
type Volume struct {
	Name          string
	HostPath      string
	ContainerPath string
	// ReadOnly mounts read-only inside the container, from an optional
	// trailing ":ro" on the short-form entry.
	ReadOnly bool
}

// Port is one short-form ports: entry. ContainerPort is what
// store.DesiredService.Port (a single container port, not a
// host:container pair) actually uses.
type Port struct {
	HostPort      int
	ContainerPort int
	// Protocol is empty for tcp (the default) or "udp".
	Protocol string
	// written is the entry as typed while it still holds variables.
	written string
}

// rawBuild exists so Parse can detect and reject build:; never
// populated into a translated Service.
type rawBuild struct {
	Context    string
	Dockerfile string
}

// Parse decodes a compose.yaml document.
func Parse(data []byte) (*File, error) {
	data, err := resolveExtends(data)
	if err != nil {
		return nil, err
	}
	envFiles, err := envFileRefsByService(data)
	if err != nil {
		return nil, err
	}
	var raw rawFile
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("compose: parse: %w", err)
	}

	f := &File{
		Version:       raw.Version,
		Services:      make(map[string]Service, len(raw.Services)),
		Domains:       raw.Domains,
		SharedVolumes: sharedFromRaw(raw.Volumes),
		HasConfigs:    len(raw.Configs) > 0,
		Unsupported:   findUnsupported(data),
		bareEnv:       bareEnvNames(data),
	}
	if f.ModelUses, err = parseModelUses(data); err != nil {
		return nil, err
	}
	// models: is read when a service lists it, so it is not an ignored key.
	if len(f.ModelUses) > 0 {
		f.Unsupported = slices.DeleteFunc(f.Unsupported, func(u UnsupportedKey) bool { return u.Key == "models" })
	}
	healthy, completed, err := parseDependsOnConditions(data)
	if err != nil {
		return nil, err
	}
	for name, svc := range raw.Services {
		svc.DependsOnHealthy = healthy[name]
		svc.DependsOnCompleted = completed[name]
		svc.EnvFiles = envFiles[name]
		// An empty entrypoint clears the image's, an empty command is unset.
		if svc.Entrypoint != nil && len(svc.Entrypoint) == 0 {
			svc.Entrypoint = Command{""}
		}
		if len(svc.Command) == 0 {
			svc.Command = nil
		}
		f.Services[name] = Service(svc)
	}
	// A service others wait on with service_completed_successfully is a one-shot even when it omits restart.
	for _, deps := range completed {
		for _, dep := range deps {
			if svc, ok := f.Services[dep]; ok && svc.Restart == "" {
				svc.Restart = "no"
				f.Services[dep] = svc
			}
		}
	}
	if err := resolveConfigFiles(f, raw.Configs); err != nil {
		return nil, err
	}
	if err := resolveSecretFiles(f, raw.Secrets); err != nil {
		return nil, err
	}
	if len(raw.Networks) > 0 {
		f.Networks = make([]string, 0, len(raw.Networks))
		for name := range raw.Networks {
			f.Networks = append(f.Networks, name)
		}
		sort.Strings(f.Networks)
	}
	if f.networks, err = parseNetworkConfigs(data); err != nil {
		return nil, err
	}
	return f, nil
}

// Validate reports every unsupported-shape problem across all
// services, not just the first, so a template author can fix them in
// one pass. Used by the direct-import path (ToDesiredServices), which
// has no build context (no git checkout, just a pasted file) to build
// a build: block from, so it rejects one outright. See ValidateForBuild
// for the git-sourced deploy-spec path, which does have one.
func (f *File) Validate() error {
	return f.validate(false, true)
}

// ValidateForBuild is Validate, except a service's build: block is
// allowed rather than rejected: used only by the git-sourced
// expand-a-compose-file-into-services path (ExpandBuildService), which
// has a real checkout to resolve a build context against, unlike the
// direct-import path Validate itself still guards. Bind mounts stay
// rejected on this path even though Validate now allows them: the
// expanded result is a spec.Service (toSpecService, expand.go), and
// spec.Volume has no host-path concept to carry one into, so allowing
// one through here would either drop it silently or produce a
// nonsensical empty-named volume downstream.
func (f *File) ValidateForBuild() error {
	return f.validate(true, false)
}

func (f *File) validate(allowBuild, allowBindMounts bool) error {
	if len(f.Services) == 0 {
		return fmt.Errorf("compose: no services declared")
	}

	errs := validateComposeServices(f, allowBuild, allowBindMounts)
	errs = append(errs, validateComposeDomainRefs(f)...)
	errs = append(errs, validateComposeDependsOn(f)...)
	errs = append(errs, validateUnsupportedTopLevel(f)...)
	errs = append(errs, validateHostAccess(f)...)
	errs = append(errs, validateStrategies(f)...)
	// The build path applies no networks, so it keeps accepting any block.
	if !allowBuild {
		errs = append(errs, validateNetworks(f)...)
	}

	if len(errs) == 0 {
		return nil
	}
	return joinErrors(errs)
}

// validateUnsupportedTopLevel rejects the blocks that have no
// translation onto this platform's model at all (unlike restart:/
// networks:, which parse into a non-blocking Notice): secrets: and
// configs: name external sources this platform has no way to fetch or
// mount, so a referencing service would otherwise silently start
// without whatever it expected there.
func validateUnsupportedTopLevel(f *File) []error {
	var errs []error
	if f.HasSecrets {
		errs = append(errs, fmt.Errorf("top-level secrets: is not supported yet; move the value into your app's own env vars or Levelrail secrets instead"))
	}
	if f.HasConfigs {
		errs = append(errs, fmt.Errorf("top-level configs: is not supported yet; move the value into your app's own env vars, a baked-in file, or a named volume instead"))
	}
	for _, name := range sortedServiceNames(f) {
		svc := f.Services[name]
		if len(svc.Secrets) > 0 {
			errs = append(errs, fmt.Errorf("service %q: secrets: is not supported yet; move the value into env or Levelrail secrets instead", name))
		}
		if len(svc.Configs) > 0 {
			errs = append(errs, fmt.Errorf("service %q: configs: is not supported yet; move the value into env, a baked-in file, or a named volume instead", name))
		}
		if svc.Deploy != nil {
			for _, key := range svc.Deploy.unsupported {
				errs = append(errs, fmt.Errorf("service %q: deploy.%s is not supported yet; it is a Swarm-specific field with no meaning outside a Swarm cluster (only deploy.resources.reservations.devices, for GPU reservations, and deploy.replicas are read)", name, key))
			}
		}
	}
	return errs
}

// validateBindMountHostPath delegates to internal/bindmount, shared with
// internal/spec (see that package's own bindmount.go for why neither
// compose nor spec can hold this directly without an import cycle).
func validateBindMountHostPath(hostPath string) error {
	return bindmount.ValidateHostPath(hostPath)
}

// validateComposeServices checks each service's own build:/image:
// declaration and volume names, split out of validate purely to keep
// that function's own cognitive complexity low.
func validateComposeServices(f *File, allowBuild, allowBindMounts bool) []error {
	var errs []error
	for _, name := range sortedServiceNames(f) {
		svc := f.Services[name]
		if svc.Build != nil && !allowBuild {
			errs = append(errs, fmt.Errorf("service %q: build: is not supported, declare a pre-built image: instead", name))
		}
		if svc.Image == "" && svc.Build == nil {
			errs = append(errs, fmt.Errorf("service %q: image is required", name))
		}
		for _, v := range svc.Volumes {
			if v.HostPath != "" {
				if !allowBindMounts {
					errs = append(errs, fmt.Errorf("service %q: bind-mount volume %q is not supported here, use a named volume instead", name, v.ContainerPath))
					continue
				}
				if socketGrantCovers(f, name, v) {
					continue
				}
				if err := validateBindMountHostPath(v.HostPath); err != nil {
					errs = append(errs, fmt.Errorf("service %q: %w", name, err))
				}
				continue
			}
			if v.Name == "" {
				errs = append(errs, fmt.Errorf("service %q: volume mounted at %q must be a named volume (\"name:/path\") or an absolute bind-mount path", name, v.ContainerPath))
			}
		}
	}
	return errs
}

// validateComposeDomainRefs checks that every x-levelrail-domains key
// names a real service in this file, split out of validate for the
// same reason validateComposeServices's own doc comment gives.
func validateComposeDomainRefs(f *File) []error {
	var errs []error
	for svcKey := range f.Domains {
		if _, ok := f.Services[svcKey]; !ok {
			errs = append(errs, fmt.Errorf("x-levelrail-domains: %q is not a service in this file", svcKey))
		}
	}
	return errs
}

// validateComposeDependsOn checks that every depends_on: entry names a
// real sibling service in this file, and that no dependency cycle
// exists: internal/spec.detectDependsOnCycle's own doc comment explains
// why a cycle must be rejected rather than left to deadlock the
// reconciler. Reference checks and cycle detection run on this file's
// own service graph, independent of internal/spec's identical check on
// app.yaml's services: map, since a compose file is validated (and its
// depends_on: entries only ever mean something) on its own, before
// internal/spec.Service.DependsOn is populated from it.
func validateComposeDependsOn(f *File) []error {
	var errs []error
	for _, name := range sortedServiceNames(f) {
		svc := f.Services[name]
		for _, dep := range svc.DependsOn {
			if dep == name {
				errs = append(errs, fmt.Errorf("service %q: depends_on must not reference itself", name))
				continue
			}
			if _, ok := f.Services[dep]; !ok {
				errs = append(errs, fmt.Errorf("service %q: depends_on references %q, which is not a service in this file", name, dep))
			}
		}
	}
	if len(errs) > 0 {
		return errs
	}
	if err := detectComposeDependsOnCycle(f); err != nil {
		return []error{err}
	}
	return nil
}

// detectComposeDependsOnCycle is internal/spec.detectDependsOnCycle's own
// algorithm, duplicated rather than shared: the two packages' service
// graphs (compose.Service vs. spec.Service) are different types, and this
// is the only place either package needs it.
func detectComposeDependsOnCycle(f *File) error {
	const (
		visiting = 1
		done     = 2
	)
	state := make(map[string]int, len(f.Services))

	var visit func(name string, path []string) error
	visit = func(name string, path []string) error {
		switch state[name] {
		case done:
			return nil
		case visiting:
			return fmt.Errorf("depends_on cycle: %s -> %s", strings.Join(path, " -> "), name)
		}
		state[name] = visiting
		for _, dep := range f.Services[name].DependsOn {
			if err := visit(dep, append(path, name)); err != nil {
				return err
			}
		}
		state[name] = done
		return nil
	}

	for _, name := range sortedServiceNames(f) {
		if err := visit(name, nil); err != nil {
			return err
		}
	}
	return nil
}

func sortedServiceNames(f *File) []string {
	names := make([]string, 0, len(f.Services))
	for name := range f.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func joinErrors(errs []error) error {
	var b strings.Builder
	b.Grow(35 + len(errs)*40)
	b.WriteString(strconv.Itoa(len(errs)))
	b.WriteString(" service(s) failed validation:")
	for _, err := range errs {
		b.WriteString("\n  - ")
		b.WriteString(err.Error())
	}
	return errors.New(b.String())
}

func validateStrategies(f *File) []error {
	var errs []error
	for _, name := range sortedServiceNames(f) {
		if err := ValidateNodeRef(f.Services[name].Node); err != nil {
			errs = append(errs, fmt.Errorf("service %q: x-levelrail-node: %w", name, err))
		}
		errs = append(errs, validateRequireMount(name, f.Services[name])...)
		switch f.Services[name].Strategy {
		case "", spec.StrategyBlueGreen, spec.StrategyRecreate, spec.StrategyRolling:
		default:
			errs = append(errs, fmt.Errorf("service %q: x-levelrail-strategy must be %q, %q or %q", name, spec.StrategyBlueGreen, spec.StrategyRecreate, spec.StrategyRolling))
		}
	}
	return errs
}

func sharedFromRaw(vols map[string]rawTopVolume) map[string]bool {
	var out map[string]bool
	for name, v := range vols {
		if v.Shared {
			if out == nil {
				out = map[string]bool{}
			}
			out[name] = true
		}
	}
	return out
}

// validateRequireMount rejects a x-levelrail-require-mount entry that names no
// bind mount of the service, so a typo cannot silently leave the guard off.
func validateRequireMount(name string, svc Service) []error {
	var errs []error
	for _, p := range svc.RequireMount {
		found := false
		for _, v := range svc.Volumes {
			if v.HostPath == p {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Errorf("service %q: x-levelrail-require-mount: %q is not a bind mount host path of this service", name, p))
		}
	}
	return errs
}
