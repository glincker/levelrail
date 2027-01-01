// Package spec parses and validates the app.yaml file: the one
// declarative file a user writes in their repo, per the app spec design.
// Validation happens in two layers. Structural shape (required fields,
// enums, string patterns, unknown-key rejection) is checked against the
// embedded JSON Schema (schema/app.schema.json), kept as the single
// source of truth so CI and the deploy-time check share one definition,
// not two hand-maintained copies that drift. Rules the schema can't
// express (a field's validity depending on another field's value) are
// checked by Validate after parsing.
package spec

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/placement"
)

// Spec is a fully parsed, schema-valid app.yaml.
type Spec struct {
	Version   int                 `yaml:"version"`
	Services  map[string]Service  `yaml:"services"`
	Databases map[string]Database `yaml:"databases,omitempty"`
}

// Service is one entry under services:.
type Service struct {
	Build Build `yaml:"build"`
	// Image is shorthand for build: {type: image, image: ...}; Parse folds it
	// into Build, so consumers only ever read Build.
	Image   string   `yaml:"image,omitempty"`
	Domains []string `yaml:"domains,omitempty"`
	Port    int      `yaml:"port,omitempty"`
	// HostPort pins the host-side port Docker binds Port to, 0 meaning
	// auto-assign (the same zero-value-means-unset convention Port
	// itself uses). Its storage home is store.DesiredService.HostPort
	// (migrations/0056_service_host_port.sql).
	HostPort int `yaml:"host_port,omitempty"`
	// BindAddress picks which network interface Port (and HostPort, if
	// pinned) binds to on the host: "private" (loopback only, the
	// default when empty), "public" (every interface, an explicit opt-
	// in), or a literal IP. See internal/bindaddr.Resolve for the exact
	// rules; EffectiveBindAddress applies the default.
	BindAddress string `yaml:"bind_address,omitempty"`
	// PublishedPorts bind straight on the host, bypassing the proxy (UDP).
	PublishedPorts []PublishedPort `yaml:"published_ports,omitempty"`
	Health         *Health         `yaml:"health,omitempty"`
	Resources      *Resources      `yaml:"resources,omitempty"`
	// Security tightens this service's container beyond the fleet defaults.
	Security *Security         `yaml:"security,omitempty"`
	Env      map[string]EnvVar `yaml:"env,omitempty"`
	// Files are inline text files written into the container before it starts.
	Files    []File `yaml:"files,omitempty"`
	Replicas int    `yaml:"replicas,omitempty"`
	Strategy string `yaml:"strategy,omitempty"`
	// Labels are arbitrary operator-supplied Docker labels applied to the
	// service's container at create time, an escape hatch for tooling
	// this platform doesn't know about (a monitoring agent or log
	// shipper that keys off container labels, a homegrown script, and
	// so on). See ValidateLabels (labels.go) for what's rejected:
	// notably, any key under ReservedLabelPrefix, kept open for this
	// platform's own bookkeeping labels.
	Labels map[string]string `yaml:"labels,omitempty"`

	// Volumes are named Docker volumes or host-directory bind mounts this
	// service's container mounts (see Volume's own doc comment for how
	// the two are distinguished): named volumes were previously a
	// database-only capability, bind mounts a compose-import-only one. A
	// named volume's Name is a logical name scoped to this service, not a
	// global Docker volume name (see internal/deploy's translation into
	// store.ServiceVolume for the actual, platform-prefixed name); two
	// services can each declare a volume named "data" without colliding.
	Volumes []Volume `yaml:"volumes,omitempty"`

	// Hooks are shell commands the reconciler runs inside this service's
	// own container at defined points in a deploy (internal/reconcile/
	// application's controller). Nil means neither is configured, the
	// same "declarative, resolved before storing" shape Health/Resources
	// already follow.
	Hooks *Hooks `yaml:"hooks,omitempty"`

	// Command overrides the image's own default CMD
	// (store.DesiredService.Command), nil meaning the image's own
	// default: the app.yaml equivalent of
	// internal/compose.Service.Command, which this mirrors. A plain argv
	// list, never shell-interpreted.
	Command []string `yaml:"command,omitempty"`

	// Entrypoint overrides the image's own ENTRYPOINT; a plain argv list. Empty keeps the stored one.
	Entrypoint []string `yaml:"entrypoint,omitempty"`

	// Processes names extra processes run from this one build: web, release
	// and workers. Nil keeps what is stored; an empty map clears it.
	Processes map[string]Process `yaml:"processes,omitempty"`

	// User runs the process as a name or uid[:gid] inside the container
	// only; empty keeps the image's USER. WorkingDir overrides WORKDIR.
	User       string `yaml:"user,omitempty"`
	WorkingDir string `yaml:"working_dir,omitempty"`

	// Runtime is the allowlisted subset of docker run options; see RuntimeOptions.
	Runtime *RuntimeOptions `yaml:"runtime,omitempty"`

	// Egress restricts this service's outbound network traffic to an
	// explicit host+port allowlist, enforced by
	// internal/reconcile/application's egress sidecar. Nil (the default,
	// and the only state every service had before this field existed)
	// means today's open-egress behavior, unchanged: this is deliberately
	// opt-in, not deny-by-default, since Levelrail runs arbitrary
	// third-party apps for existing users rather than AX's own
	// tightly-scoped agent sandboxes, and defaulting every existing app
	// to deny-all egress on upgrade would be a breaking change.
	Egress *Egress `yaml:"egress,omitempty"`

	// Tolerations let the service land on nodes carrying matching taints.
	// Affinity steers it by node labels and by the workloads on each node.
	// Both are optional; omitted keeps today's placement.
	Tolerations []placement.Toleration `yaml:"tolerations,omitempty"`
	Affinity    *placement.Affinity    `yaml:"affinity,omitempty"`

	// DNS lists extra internal names that resolve to this service (beta).
	DNS *DNS `yaml:"dns,omitempty"`

	// Workload per-node runs one replica on every eligible node. Ordered is
	// reserved, not yet scheduled: it validates but the reconciler ignores it.
	Workload string   `yaml:"workload,omitempty"`
	PerNode  *PerNode `yaml:"perNode,omitempty"`
	Ordered  *Ordered `yaml:"ordered,omitempty"`

	// Init containers run to completion in order before every start of the app container.
	Init []InitContainer `yaml:"init,omitempty"`

	// Sidecars start before the app container and stop after it.
	Sidecars []Sidecar `yaml:"sidecars,omitempty"`

	// LoadBalancer configures balancing across this service's replicas
	// (internal/loadbalancer). Nil keeps the plain single-upstream route.
	LoadBalancer *loadbalancer.Config `yaml:"loadbalancer,omitempty"`

	// UpstreamProtocol is how the ingress reaches this service: "http" (default) or "h2c"
	// for gRPC and other cleartext HTTP/2 servers. Empty keeps the saved value.
	UpstreamProtocol string `yaml:"upstreamProtocol,omitempty"`
	// MaxInFlight caps requests in flight per replica; 0 keeps the saved value.
	MaxInFlight int `yaml:"maxInFlight,omitempty"`

	// Budget caps this service's monthly egress and cost. Nil leaves any
	// budget set from the dashboard or CLI alone.
	Budget *Budget `yaml:"budget,omitempty"`

	// Autoscale owns this service's replica count within min and max. Nil
	// leaves any policy set from the dashboard or CLI alone.
	Autoscale *Autoscale `yaml:"autoscale,omitempty"`
	// Images sets how many deploy images the cleanup keeps for this service.
	// Nil leaves any count set from the dashboard or CLI alone.
	Images *ImageRetention `yaml:"images,omitempty"`
	// Next tunes Next.js apps, such as the shared Redis cache.
	Next *Next `yaml:"next,omitempty"`
	// Canary tunes staged canary releases (strategy: canary). Nil uses the
	// APP_CANARY_* defaults.
	Canary *Canary `yaml:"canary,omitempty"`
	// Rollout tunes how strategy: rolling replaces replicas and the
	// disruption budget voluntary operations must respect.
	Rollout *Rollout `yaml:"rollout,omitempty"`

	// Contexts overrides env and build settings for deploy-preview,
	// branch-deploy or a "branch:<pattern>" context. Production is the
	// service's own settings.
	Contexts map[string]ContextConfig `yaml:"contexts,omitempty"`

	// DependsOn names sibling services: keys (within this same Spec, or
	// within the same compose file for a compose-expanded service, see
	// internal/compose.ExpandBuildService) this service waits on before
	// the reconciler starts its own containers: internal/reconcile/
	// application.Controller does not create a container for this
	// service until every named dependency has at least one running
	// container. This matches real Docker Compose's own default
	// depends_on: semantic (service_started, not service_healthy): a
	// start-order guarantee, not a health-based wait. See Validate for
	// the reference and cycle checks.
	DependsOn []string `yaml:"dependsOn,omitempty"`

	// StartAfter lists "app:<name>" or "database:<name>" that must be ready
	// before this service starts. Nil keeps what is stored, empty clears it.
	StartAfter []string `yaml:"startAfter,omitempty"`

	// Restart "no" or "on-failure[:N]" runs the service to completion, as in compose.
	Restart string `yaml:"restart,omitempty"`

	// Jobs are cron-scheduled commands run for this service, each in a
	// fresh container of its image (or exec'd into the running one), kept
	// in step with this list on every deploy. Nil leaves jobs created
	// through the dashboard or CLI alone; an explicit empty list removes
	// every spec-declared job.
	Jobs []Job `yaml:"jobs,omitempty"`

	// Routes, Headers and Static shape a build.type: static site: redirects
	// and rewrites, response headers, and the SPA, clean URL and 404 options.
	Routes  []Route        `yaml:"routes,omitempty"`
	Headers []HeaderRule   `yaml:"headers,omitempty"`
	Static  *StaticOptions `yaml:"static,omitempty"`
}

// Job is one entry under a service's jobs:. Durations use Go syntax
// ("30s", "10m", "1h"); Memory the same "512Mi"/"1Gi" shape as resources.
type Job struct {
	Name     string   `yaml:"name"`
	Schedule string   `yaml:"schedule"`
	Command  []string `yaml:"command,omitempty"`
	// HTTP makes the job call a path on the app itself instead of running
	// Command; exactly one of the two is set.
	HTTP     *JobHTTP `yaml:"http,omitempty"`
	Timezone string   `yaml:"timezone,omitempty"`
	// Mode is "fresh" (default, a new container from the service's image
	// and spec) or "exec" (inside the running container).
	Mode string `yaml:"mode,omitempty"`
	// Concurrency is "allow", "forbid" (default) or "replace".
	Concurrency     string  `yaml:"concurrency,omitempty"`
	Timeout         string  `yaml:"timeout,omitempty"`
	Retries         int     `yaml:"retries,omitempty"`
	RetryBackoff    string  `yaml:"retryBackoff,omitempty"`
	CatchUp         string  `yaml:"catchUp,omitempty"`
	CatchUpLookback string  `yaml:"catchUpLookback,omitempty"`
	CPU             float64 `yaml:"cpu,omitempty"`
	Memory          string  `yaml:"memory,omitempty"`
	WarnAfter       string  `yaml:"warnAfter,omitempty"`
	// Enabled defaults to true when omitted.
	Enabled *bool `yaml:"enabled,omitempty"`
}

// JobHTTP is the request an http job sends to its app. Header values are
// literals or references to an app env secret, never secret text.
type JobHTTP struct {
	Path       string      `yaml:"path"`
	Method     string      `yaml:"method,omitempty"`
	Body       string      `yaml:"body,omitempty"`
	Background bool        `yaml:"background,omitempty"`
	Headers    []JobHeader `yaml:"headers,omitempty"`
}

// JobHeader is one request header: Value is a literal, SecretRef names an
// env var holding the secret, Prefix (for example "Bearer ") precedes it.
type JobHeader struct {
	Name      string `yaml:"name"`
	Value     string `yaml:"value,omitempty"`
	SecretRef string `yaml:"secretRef,omitempty"`
	Prefix    string `yaml:"prefix,omitempty"`
}

// EgressModeAllowlist is the only meaningful Egress.Mode value today; see
// Egress's own doc comment for why the block is opt-in rather than
// defaulting to deny-all.
const EgressModeAllowlist = "allowlist"

// Egress is a service's outbound network policy.
type Egress struct {
	Mode  string        `yaml:"mode"`
	Allow []EgressAllow `yaml:"allow,omitempty"`
}

// EgressAllow is one host+port pair a service's outbound traffic may
// reach when Egress.Mode is allowlist. Host is a bare hostname, resolved
// (and re-resolved on an interval, DNS records aren't static) by the
// egress sidecar rather than pinned to an IP at deploy time.
type EgressAllow struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
	// PortEnd closes a range starting at Port; resource files only, app.yaml's schema has no such key.
	PortEnd int `yaml:"port_end,omitempty"`
}

// Hooks are the two deploy-lifecycle commands a service can declare.
// Both run via "sh -c" inside the newly created container (see
// internal/reconcile/application.Controller's own doc comment for the
// full timing and failure-handling contract): PreDeploy before the
// container's readiness probe and before any old container is retired,
// PostDeploy after the whole replica set has cut over. Either field may
// be set alone.
type Hooks struct {
	PreDeploy  string `yaml:"preDeploy,omitempty"`
	PostDeploy string `yaml:"postDeploy,omitempty"`
}

// Volume is one entry under a service's volumes:. Exactly one of Name (a
// named Docker volume) or HostPath (a bind mount of a real host
// directory, gated the same as internal/compose's own bind-mount support:
// see validateBindMountHostPath) is set; see Validate. ReadOnly is only
// meaningful alongside HostPath, matching store.ServiceBindMount.
type Volume struct {
	Name     string `yaml:"name,omitempty"`
	HostPath string `yaml:"hostPath,omitempty"`
	Path     string `yaml:"path"`
	ReadOnly bool   `yaml:"readOnly,omitempty"`
	// RequireMount makes the reconciler refuse to start while HostPath is not
	// on a mounted disk, so an unmounted drive never gets an empty folder.
	RequireMount bool `yaml:"requireMount,omitempty"`
}

// Build input types: the app spec's build.type values, matching the
// BuildKit-based build detection (Dockerfile, Compose, Railpack, static)
// plus one non-build type: a prebuilt image already sitting in a
// registry, deployed as-is with no build step at all (see Build.Image
// and internal/deploy's deployImage).
const (
	BuildDockerfile = "dockerfile"
	BuildCompose    = "compose"
	BuildRailpack   = "railpack"
	BuildStatic     = "static"
	BuildImage      = "image"
)

// PendingImageTag is the tag an app is created with when its first image
// has not been built yet (the CLI's own git-build path, which must send
// some image for an app POST that requires one). It never names a real
// registry image, so the application reconciler treats it as "not built
// yet" rather than something to pull.
const PendingImageTag = ":pending"

// IsPendingImage reports whether image is a PendingImageTag placeholder.
func IsPendingImage(image string) bool {
	return strings.HasSuffix(image, PendingImageTag)
}

// Deploy strategies, part of the app spec. Blue-green is the effective
// default, since it's easier to get right than rolling with a single
// replica, applied by DefaultStrategy when Strategy is empty, not
// baked into the schema itself.
const (
	StrategyRolling   = "rolling"
	StrategyRecreate  = "recreate"
	StrategyBlueGreen = "blue-green"
	// StrategyCanary saves the canary: policy; the stable promotion itself
	// still rolls out blue-green.
	StrategyCanary = "canary"
)

// DefaultReplicas is used when a service doesn't set replicas.
const DefaultReplicas = 1

// Build describes how a service's image gets built.
type Build struct {
	Type string `yaml:"type"`
	Path string `yaml:"path,omitempty"`
	// BaseDirectory scopes the build context to a subdirectory of the
	// repo, e.g. "apps/web" in a monorepo. Empty means the repo root.
	// Meaningful for dockerfile, railpack, and static; not meaningful
	// for image (nothing gets built) or compose (the compose file's own
	// context: field already scopes each service).
	BaseDirectory string `yaml:"baseDirectory,omitempty"`
	// WatchPaths and WatchPathsIgnore are globs: a push touching nothing they
	// let through skips the deploy. Both empty means every push deploys.
	WatchPaths       []string `yaml:"watchPaths,omitempty"`
	WatchPathsIgnore []string `yaml:"watchPathsIgnore,omitempty"`
	// Command is the shell command that builds a static site, run in a
	// sandboxed build container. Only meaningful for build.type: static.
	Command string `yaml:"command,omitempty"`
	// Publish is the directory the build writes the site to, relative to the
	// base directory. Required with Command; the files in it are what is served.
	Publish string `yaml:"publish,omitempty"`
	// Image is a full registry reference (e.g.
	// "ghcr.io/org/app:v1.2.3"), only meaningful for build.type: image:
	// a CI pipeline (or anything else) already built and pushed this
	// exact image, so there is nothing for this control plane to build,
	// only to deploy as-is. See internal/deploy's deployImage.
	Image string `yaml:"image,omitempty"`
	// RegistryCredential names a store.RegistryCredential (by its Name,
	// not ID: app.yaml is hand-written, an opaque ID would be hostile
	// to author) to authenticate with when pulling Image from a private
	// registry. Empty means an unauthenticated (public) pull.
	RegistryCredential string `yaml:"registryCredential,omitempty"`
	// Args are Dockerfile build-time ARG values (e.g. a base image
	// version, a build-time feature flag), passed through as
	// --build-arg equivalents to BuildKit. Only meaningful for
	// build.type: dockerfile.
	Args map[string]string `yaml:"args,omitempty"`
	// Secrets names app secrets mounted as BuildKit secrets (id = name)
	// for RUN --mount=type=secret. Only meaningful for dockerfile.
	Secrets []string `yaml:"secrets,omitempty"`
	// Target is the Dockerfile stage to build; it wins over the app's saved build setting.
	Target string `yaml:"target,omitempty"`
}

// Health holds a service's readiness and liveness probe configuration.
type Health struct {
	Readiness *Probe `yaml:"readiness,omitempty"`
	Liveness  *Probe `yaml:"liveness,omitempty"`
	// Startup holds liveness off until it passes once, so a slow starter is
	// not restarted for failing liveness while it boots. It also gates a
	// deploy when no readiness probe is set.
	Startup *Probe `yaml:"startup,omitempty"`
	// ReadyTimeout overrides how long a fresh deploy waits for Readiness
	// to pass before the deploy is marked ReadinessFailed (internal/
	// reconcile/application.defaultReadyBudget, 60s, when unset). A slow
	// cold start (a JVM app, a big migration, a slow external connection)
	// can legitimately take longer than 60s without ever being unhealthy.
	ReadyTimeout string `yaml:"readyTimeout,omitempty"`
	// SelfHeal false stops the reconciler from recreating or restarting the app on its own; nil keeps it on.
	SelfHeal *bool `yaml:"selfHeal,omitempty" json:"selfHeal,omitempty"`
}

// Probe is a single health check: an HTTP(S) request to Path, a command run
// inside the container when Exec is set, or a TCP connect to the service
// port when TCP is true.
type Probe struct {
	// Port is the container port an HTTP or TCP check dials instead of the service port; 0 keeps the service port.
	Port   int    `yaml:"port,omitempty" json:"port,omitempty"`
	Path   string `yaml:"path,omitempty"`
	Scheme string `yaml:"scheme,omitempty" json:"scheme,omitempty"`
	Host   string `yaml:"host,omitempty" json:"host,omitempty"`
	// Headers are extra request headers, stored in plain text.
	Headers         map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	TLSSkipVerify   bool              `yaml:"tls_skip_verify,omitempty" json:"tls_skip_verify,omitempty"`
	FollowRedirects *bool             `yaml:"follow_redirects,omitempty" json:"follow_redirects,omitempty"`
	ExpectedStatus  StatusCodes       `yaml:"expected_status,omitempty" json:"expected_status,omitempty"`
	Exec            ExecCommand       `yaml:"exec,omitempty" json:"exec,omitempty"`
	TCP             bool              `yaml:"tcp,omitempty" json:"tcp,omitempty"`
	Interval        string            `yaml:"interval,omitempty"`
	Timeout         string            `yaml:"timeout,omitempty"`
	Failures        int               `yaml:"failures,omitempty"`
}

// Security holds per-service container hardening overrides.
type Security struct {
	// ReadOnlyRootfs mounts the root filesystem read-only, with tmpfs on /tmp
	// and /run. nil inherits the fleet default (off unless the operator set
	// APP_CONTAINER_READONLY_ROOTFS), false opts out of a fleet-wide true.
	ReadOnlyRootfs *bool `yaml:"read_only_rootfs,omitempty" json:"read_only_rootfs,omitempty"`
}

// Resources holds a service's resource limits and, optionally, the smaller
// requests placement and quota count instead.
type Resources struct {
	Memory string  `yaml:"memory,omitempty"`
	CPU    float64 `yaml:"cpu,omitempty"`
	// Requests is what placement and quota reserve. Unset fields fall back to
	// the limit, so an app without requests behaves as it always did.
	Requests *ResourceRequests `yaml:"requests,omitempty"`
	// SwapMemory caps memory plus swap combined, the same "512Mi"/"1Gi"
	// shape as Memory (Docker's own MemorySwap semantics); only
	// meaningful alongside Memory, see Validate.
	SwapMemory string `yaml:"swapMemory,omitempty"`
	// CPUSet pins the container to specific host CPUs, Docker's own
	// cpuset-cpus format (e.g. "0-3" or "0,2").
	CPUSet string `yaml:"cpuSet,omitempty"`
	// GPU requests NVIDIA GPUs; the service is placed only on a node
	// with a usable GPU. nil means no GPU.
	GPU *GPU `yaml:"gpu,omitempty"`
}

// ResourceRequests is the reserved share of a service's resources: the same
// "512Mi" memory and core-count CPU shapes as the limits.
type ResourceRequests struct {
	Memory string  `yaml:"memory,omitempty"`
	CPU    float64 `yaml:"cpu,omitempty"`
}

// Supported managed database engines: Postgres and Redis shipped as
// first-class resources in the initial release, MySQL, MongoDB,
// MariaDB, KeyDB, ClickHouse, and Dragonfly joined once
// internal/reconcile/database's controller grew matching engine cases.
const (
	EngineFake        = "" // zero value only, never valid; see Validate
	EnginePostgres    = "postgres"
	EngineRedis       = "redis"
	EngineMySQL       = "mysql"
	EngineMongoDB     = "mongodb"
	EngineDocumentDB  = "documentdb"
	EngineDynamoDB    = "dynamodb"
	EngineMariaDB     = "mariadb"
	EngineKeyDB       = "keydb"
	EngineClickHouse  = "clickhouse"
	EngineDragonfly   = "dragonfly"
	EngineValkey      = "valkey"
	EngineMeilisearch = "meilisearch"
	EngineQdrant      = "qdrant"
	EngineTypesense   = "typesense"
	EngineMemcached   = "memcached"
	EngineNATS        = "nats"
	EngineRabbitMQ    = "rabbitmq"
)

// Database is one entry under databases:.
type Database struct {
	Engine  string  `yaml:"engine"`
	Version string  `yaml:"version,omitempty"`
	Backup  *Backup `yaml:"backup,omitempty"`
	// EphemeralInPreviews opts this database into a disposable,
	// preview-scoped instance of its own (a full container, its own
	// volume, its own credentials) rather than sharing whatever this
	// database resolves to in production: one per pull request, created
	// alongside the preview and destroyed with it, with no restore path
	// once torn down. Off by default, like every other opt-in toggle in
	// this codebase; only meaningful for a database attached to an app
	// with preview environments enabled (store.GitSource.PreviewEnabled).
	EphemeralInPreviews bool `yaml:"ephemeralInPreviews,omitempty"`
	// IsolatedInPreviews opts this database into an isolated credential
	// per preview, created on this same existing database (no new
	// container, no new volume) rather than the whole disposable
	// instance EphemeralInPreviews creates: a Postgres role, or a Redis
	// ACL user scoped to its own key prefix. Ignored when
	// EphemeralInPreviews is also set, since an ephemeral instance
	// already has its own credentials. Postgres and Redis only today.
	// Off by default.
	IsolatedInPreviews bool `yaml:"isolatedInPreviews,omitempty"`
	// SeedFrom picks what an ephemeral preview instance starts with:
	// "latest" restores the newest succeeded backup of the database
	// named by this entry's key, "none" (the default) starts empty.
	// Only read when EphemeralInPreviews is set.
	SeedFrom string `yaml:"seedFrom,omitempty"`
}

// Values SeedFrom accepts; empty means SeedFromNone.
const (
	SeedFromNone   = "none"
	SeedFromLatest = "latest"
)

// Backup describes a database's backup schedule.
type Backup struct {
	Schedule string `yaml:"schedule"`
	Retain   int    `yaml:"retain,omitempty"`
}

// Parse validates raw app.yaml bytes against the embedded JSON Schema,
// then unmarshals into a Spec and runs the semantic checks the schema
// can't express. Both layers must pass for Parse to succeed; a caller
// never sees a Spec that's schema-valid but semantically broken, or vice
// versa.
func Parse(data []byte) (*Spec, error) {
	if err := validateAgainstSchema(data); err != nil {
		return nil, err
	}

	var s Spec
	if err := yamlUnmarshalStrict(data, &s); err != nil {
		return nil, fmt.Errorf("spec: parse: %w", err)
	}

	if err := s.normalizeImageShorthand(); err != nil {
		return nil, err
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}

	return &s, nil
}

// normalizeImageShorthand folds a service-level image: into Build.
func (s *Spec) normalizeImageShorthand() error {
	for name, svc := range s.Services {
		if svc.Image == "" {
			continue
		}
		switch {
		case svc.Build.Type == "" && svc.Build.Image == "":
			svc.Build = Build{Type: BuildImage, Image: svc.Image}
		case svc.Build.Type == BuildImage && (svc.Build.Image == "" || svc.Build.Image == svc.Image):
			svc.Build.Image = svc.Image
		default:
			return fmt.Errorf("spec: service %q: image conflicts with build, set one or the other", name)
		}
		svc.Image = ""
		s.Services[name] = svc
	}
	return nil
}

// yamlUnmarshalStrict decodes with KnownFields(true), rejecting any YAML
// key with no matching struct field. The embedded JSON Schema already
// rejects unknown top-level shape via additionalProperties: false, but
// this is a second, independent guard: if the schema and these structs
// ever drift apart (a field added to one and not the other), this catches
// it as a decode error during development rather than a silently
// dropped field in production.
func yamlUnmarshalStrict(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(out)
}
