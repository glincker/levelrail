// Package docker wraps the Docker Engine API. Every call goes through the
// SDK's HTTP-over-socket client, never a shelled-out `docker` CLI command,
// per the project's rules for node communication and orchestration. This
// file defines the narrow interface reconcile controllers depend on, so
// tests can fake it without a daemon.
package docker

import (
	"context"
	"io"
	"time"

	"github.com/moby/moby/api/types/registry"
)

// PortBinding maps one container port to a host port. In a ContainerSpec,
// HostPort of 0 means "let Docker assign one"; in an observed
// ContainerState it's always the concrete port actually bound, never 0.
//
// Host ports, not direct container-IP routing, on purpose: this process
// runs as a plain host process today (the agent's single-node mode,
// where control plane and agent share a process), and container IPs on
// Docker's bridge network are only reachable from
// the host on Linux, not from Docker Desktop's macOS VM boundary. Every
// target this matters for (a Linux managed node, and this Mac during
// development) can always reach localhost:hostPort, so that's the one
// mechanism used everywhere rather than branching on platform.
type PortBinding struct {
	ContainerPort int
	HostPort      int
	// HostIP is the interface a published port binds to. Empty is
	// treated as 0.0.0.0 (every interface) by Create, matching Docker's
	// own default: resolving the "private"/"public"/literal-IP shorthand
	// this maps from (internal/bindaddr) into a concrete IP is the
	// caller's job, the same "translation is the caller's job, keep this
	// package spec-agnostic" reasoning Resources' own doc comment gives.
	HostIP string
	// Protocol is "tcp" or "udp". Empty is treated as "tcp" by Create.
	Protocol string
}

// Resources caps a container's memory and CPU, in the Engine API's own
// units directly (bytes, nano-CPUs) rather than an invented "cores as
// float64" indirection. Translating from app.yaml's human-friendly units
// (spec.Resources: "512Mi", 0.5 cores) into these is the caller's job,
// keeping this package spec-agnostic, same as ContainerSpec.Image being
// a plain string rather than something spec-aware.
type Resources struct {
	MemoryBytes int64
	NanoCPUs    int64
	// SwapMemoryBytes is Docker's own MemorySwap: total memory plus swap
	// combined, only meaningful alongside MemoryBytes.
	SwapMemoryBytes int64
	// CPUSetCPUs pins the container to specific host CPUs, Docker's own
	// cpuset-cpus format (e.g. "0-3" or "0,2").
	CPUSetCPUs string
	// IOReadBps and IOWriteBps cap disk throughput in bytes per second on the
	// data-root device; NetMbit is reported only, since Docker has no bandwidth cap.
	IOReadBps  int64
	IOWriteBps int64
	NetMbit    int64
}

// GPURequest asks Docker for NVIDIA GPUs via a DeviceRequest. Count -1
// means every GPU; DeviceIDs (indexes or UUIDs) and Count are mutually
// exclusive, DeviceIDs wins when both are set.
type GPURequest struct {
	Count     int
	DeviceIDs []string
}

// ContainerState is the observed state of a single container, trimmed to
// the fields a controller actually needs to decide what to do next.
type ContainerState struct {
	ID    string
	Name  string
	Image string
	// ImageID is the local image ID the container actually runs, empty
	// when the transport does not report it.
	ImageID string
	// Created is when the container was created, zero when unknown.
	Created time.Time
	// Paused is a frozen container: it holds memory and ports but runs nothing.
	Paused  bool
	Running bool
	// Health is the Docker health status (healthy, unhealthy, starting), empty without a healthcheck.
	Health string
	// Ports reflects live port bindings. Docker only actually binds a
	// container's published ports once it's running, so this is empty
	// for a created-but-not-yet-started container, not an error.
	Ports []PortBinding
	// ConfiguredPorts are the bindings the container was created with,
	// read only for a stopped container (whose Ports is always empty) so a
	// caller can still tell a stale port from a current one.
	ConfiguredPorts []PortBinding
	// Labels are the container's own Docker labels, verbatim, including
	// internal/spec.InstanceLabelKey when the creating control-plane
	// instance set one. Callers doing cleanup/stale-detection across a
	// name-prefix match (internal/reconcile/application's
	// staleContainers) use this to additionally confirm a matching-name
	// container was actually created by this same instance before
	// treating it as this service's own leftover; see
	// InstanceLabelKey's own doc comment for why a name/brand match
	// alone isn't enough on a Docker daemon shared by more than one
	// control-plane instance.
	Labels map[string]string
	// LabelsUnknown is set by a remote transport that received no labels,
	// which an agent older than the labels field cannot tell from none.
	LabelsUnknown bool
	// Networks lists the Docker networks the container is attached to with
	// its address on each. Only the local Docker client reports it.
	Networks []ContainerNetwork
}

// NetworkAliasRuntime is an optional Runtime capability for DNS aliases on a
// network. Remote node transports implement NodeNetworkAliasRuntime instead.
type NetworkAliasRuntime interface {
	// NetworkAliases returns containerID's aliases on network, empty when not attached.
	NetworkAliases(ctx context.Context, network, containerID string) ([]string, error)
	// NetworkConnectAliased is NetworkConnect with DNS aliases for the new endpoint.
	NetworkConnectAliased(ctx context.Context, network, containerID string, aliases []string) error
}

// NodeNetworkAliasRuntime is the same capability on a remote node. Its names differ on purpose: users
// of NetworkAliasRuntime trust ContainerState.Networks, which a remote transport leaves empty.
type NodeNetworkAliasRuntime interface {
	// NodeNetworkAliasesSupported is false for an agent too old to be asked.
	NodeNetworkAliasesSupported() bool
	// NodeContainerNetworks returns every network containerID is on, with its aliases there.
	NodeContainerNetworks(ctx context.Context, containerID string) ([]ContainerNetworkDetail, error)
	// NodeNetworkConnectAliased is NetworkConnect with DNS aliases for the new endpoint.
	NodeNetworkConnectAliased(ctx context.Context, network, containerID string, aliases []string) error
}

// ContainerNetwork is one network attachment of a container.
type ContainerNetwork struct {
	Name      string
	IPAddress string
}

// VolumeMount attaches one named Docker volume to a path inside a
// container, e.g. Postgres's /var/lib/postgresql/data or Redis's /data.
// Name is a Docker volume name, not a host path: bind
// mounts aren't exposed here, keeping this package's surface to what a
// single-node managed database actually needs today.
type VolumeMount struct {
	Name          string
	ContainerPath string
	// ReadOnly mounts the volume read-only inside the container. False
	// (read-write) for every caller before internal/backup's volume
	// archiver started setting it explicitly true, so this is
	// byte-identical to every mount created before this field existed.
	ReadOnly bool
	// NoCopy keeps Docker from copying image files into the volume and marks
	// it as external storage Levelrail never chowns (a network share).
	NoCopy bool
}

// BindMount attaches a real host directory to a path inside a
// container, HostPath a real filesystem path on whichever node the
// container runs on, not a Docker volume name (VolumeMount's own doc
// comment above). internal/reconcile/application is the only caller
// today, translating store.ServiceBindMount into this at container-
// create time; internal/api gates persisting a non-empty BindMounts to
// AbilityRoot callers and rejects the deny-listed host paths
// internal/compose's own validateBindMountHostPath defines, both
// upstream of this package, which trusts HostPath the same way it
// already trusts VolumeMount.Name.
type BindMount struct {
	HostPath      string
	ContainerPath string
	ReadOnly      bool
}

// RestartPolicySyncer is implemented by runtimes that can change a live
// container's restart policy without recreating it. SyncRestartPolicy
// reports whether it had to change anything.
type RestartPolicySyncer interface {
	SyncRestartPolicy(ctx context.Context, id, want string) (changed bool, err error)
}

// ContainerSpec is desired state for a container a controller wants to
// exist.
//
// RestartPolicy defaults to Docker's "no" and is set only for long-running
// app containers by the application controller, from the stored runtime
// setting containers.restart_policy, so apps return after a host reboot.
//
// No health check field either: the app spec's readiness/liveness probes
// are modeled on Kubernetes' prober pattern (the controller calls out to
// the container, not the container reporting its own health via Docker's
// HEALTHCHECK state machine), the same design choice ADR 002's
// Consequences section already commits to over Coolify's confirmed
// weaker alternative (health check disabled by default, gated entirely
// on Docker's own HEALTHCHECK). The prober itself belongs in the
// application controller (Phase 1), not here; this package
// only needs to make a container reachable, via Ports above.
type ContainerSpec struct {
	// IODevice is the block device the IO caps apply to; Create fills it from
	// the daemon data root when a cap is set and this is empty.
	IODevice  string
	Name      string
	Image     string
	Ports     []PortBinding
	Env       map[string]string
	Resources *Resources
	// GPU, when non-nil, attaches NVIDIA GPUs through the nvidia
	// container runtime. nil means no GPU device request.
	GPU *GPURequest
	// ShmSizeBytes sizes /dev/shm. 0 keeps Docker's default.
	ShmSizeBytes int64
	// Volumes are named Docker volumes to mount at create time. A
	// database controller is the first caller; ordinary
	// application containers leave this nil.
	Volumes []VolumeMount
	// BindMounts are real host directories to mount at create time
	// (BindMount's own doc comment). Nil for every service before this
	// field existed and for the ordinary stateless service today.
	BindMounts []BindMount
	// ManagedRepoBind is the backup runner's own restic repository bind, never set from an app or user spec.
	ManagedRepoBind string
	// PluginRunBind marks the plugin supervisor's own run dir bind, never set from an app or user spec.
	PluginRunBind bool
	// DNS lists nameserver IPs Docker writes into the container's
	// /etc/resolv.conf, ahead of whatever the daemon would otherwise
	// configure. Empty/nil is byte-identical to today: only a caller
	// that resolved a real, container-reachable mesh DNS address
	// (cmd/levelrail/mesh.go's containerDNSAddr) ever sets this, and
	// only when the mesh is actually enabled and running.
	DNS []string
	// ExtraHosts are "name:ip" entries Docker writes into /etc/hosts, used
	// to resolve a cross-node database's mesh name without a DNS server.
	ExtraHosts []string
	// Labels are applied to the container verbatim via the Engine API's
	// own label mechanism (container.Config.Labels), operator-supplied
	// custom Docker labels (internal/spec.Service.Labels, an escape
	// hatch for external tooling that keys off container labels). This
	// package stays spec-agnostic (same reasoning as Image being a
	// plain string, not something spec-aware, this struct's own doc
	// comment above): it trusts Labels arrived here already validated,
	// the same way it already trusts Env and every other field. See
	// internal/spec.ValidateLabels for what's rejected before a caller
	// ever builds a ContainerSpec with this set. Client.Create merges in
	// its own configured instance label (WithInstanceLabel) on top of
	// whatever's here; that merge never mutates this map.
	Labels map[string]string
	// Network attaches the container to a non-default Docker network at
	// create time, with Alias as the name sibling containers on that
	// network can reach it by (Docker's embedded per-network DNS
	// resolves it). Nil means Docker's default "bridge" network,
	// unchanged from every container this codebase created before this
	// field existed: that network has no embedded DNS, so this is what
	// makes multi-service apps able to reach each other by name at all.
	Network *NetworkAttachment
	// RegistryAuth authenticates the image pull (Create's own ensureImage
	// step) against a private registry. Nil means an unauthenticated
	// pull, unchanged from every container this codebase created before
	// this field existed.
	RegistryAuth *RegistryAuth
	// OnPull, when set, receives throttled image pull progress from Create.
	// Not carried over the agent transport: a remote node pulls silently.
	OnPull func(PullEvent)
	// Command overrides the image's own default CMD. Nil means the
	// image's own default, unchanged from every container this codebase
	// created before this field existed. First caller:
	// internal/reconcile/cloudflaretunnel, whose cloudflared image needs
	// an explicit "tunnel run" argument rather than relying on the
	// image's bare entrypoint.
	Command []string
	// Entrypoint overrides the image's own default ENTRYPOINT. Nil means
	// the image's own default, unchanged from every container this
	// codebase created before this field existed. First caller:
	// internal/reconcile/registry, which needs to write an htpasswd file
	// from injected env before handing off to the registry image's real
	// entrypoint.
	Entrypoint []string
	// ForcePull skips ensureImage's local-presence check and always pulls
	// Image fresh, even when a tag by that name already exists locally:
	// the only way a caller can be sure a mutable tag (":latest" and
	// similar) actually reflects a real upstream update rather than
	// whatever Docker's own tag-based caching happened to keep around.
	// False is unchanged from every container this codebase created
	// before this field existed. Populated from
	// store.DesiredService.PullPolicy == store.PullPolicyAlways.
	ForcePull bool
	// CapAdd lists Linux capabilities added beyond Docker's own default
	// set (container.HostConfig.CapAdd), nil meaning none, unchanged from
	// every container this codebase created before this field existed.
	// First caller: internal/reconcile/application's egress sidecar,
	// which needs NET_ADMIN to install iptables/ipset rules inside the
	// network namespace it shares with the app container.
	CapAdd []string
	// NetworkMode sets container.HostConfig.NetworkMode directly, the
	// Engine API's own string format (e.g. "container:<id>" to join
	// another container's network namespace instead of getting one of
	// its own). Empty leaves HostConfig.NetworkMode unset, Docker's
	// default ("default", meaning the Network field above or the default
	// bridge network), unchanged from every container this codebase
	// created before this field existed. Mutually meaningful alongside
	// Network only in the sense that Docker itself rejects combining a
	// non-default NetworkMode with an EndpointsConfig attachment; callers
	// that set NetworkMode leave Network nil.
	NetworkMode string
	// ReservedNetwork lets the tunnel connector, and nothing else, join its own
	// network. Not carried over the agent transport, so remote nodes refuse it.
	ReservedNetwork bool
	// CPUShares is the relative CPU weight under contention (Docker's
	// default is 1024). 0 keeps the default. Local nodes only; not carried
	// over the agent transport.
	CPUShares int64
	// OomScoreAdj biases the kernel OOM killer toward this container
	// (higher dies first). 0 keeps the default. Local nodes only.
	OomScoreAdj int
	// PidsLimit overrides the hardening pids limit when positive.
	PidsLimit int64
	// Hardened forces the strictest container profile whatever the global
	// hardening mode: read-only root filesystem, every capability dropped
	// with none added back, no-new-privileges, a PID limit and a small
	// noexec /tmp. Used for untrusted workloads such as plugins.
	Hardened bool
	// HardenedCapAdd lists the only capabilities a Hardened container gets
	// back after the drop-all, for a helper that must keep file ownership.
	HardenedCapAdd []string
	// RestartPolicy is a Docker restart policy name. Empty keeps "no": only a
	// container no reconciler owns, such as a managed proxy, sets it.
	RestartPolicy string
	// User runs the container process as this uid[:gid]. Empty keeps the image's user.
	User string
	// WorkingDir overrides the image's WORKDIR. Empty keeps the image's.
	WorkingDir string
	// UsernsMode is the engine's user namespace mode, such as "auto" or
	// "keep-id" (Podman). Empty keeps the engine default.
	UsernsMode string
	// SecurityOpt lists extra --security-opt entries. Added after the
	// hardening defaults, never replacing them.
	SecurityOpt []string
	// Devices are "host[:container[:perms]]" passthrough entries, for
	// example /dev/fuse.
	Devices []string
	// GrantedDevices are the Devices entries a template grant approved; only these reach the create guard.
	GrantedDevices []string
	// HostNetworkGranted says NetworkMode host came from a template grant, so a guard lets it through.
	HostNetworkGranted bool
	// Files are inline files written into the container before it starts.
	Files []FileMount
	// SecretFiles are mounted read-only from host memory. Local nodes only.
	SecretFiles []SecretFile `json:"-"`
	// Tmpfs is "path:opts" in-memory mounts; the spec layer requires a size.
	Tmpfs []string
	// Ulimits are per-process resource limits.
	Ulimits []Ulimit
	// Init runs a minimal init as PID 1.
	Init bool
	// StopTimeoutSeconds is applied at create and used by Stop; nil keeps the caller's grace.
	StopTimeoutSeconds *int
	// Platform pins the image architecture ("linux/amd64"); empty uses the node default.
	Platform string
	// Sysctls are namespaced kernel settings, already limited to a safe list upstream.
	Sysctls map[string]string
	// CapDrop lists capabilities removed on top of any hardening profile.
	CapDrop []string
	// AutoRemove deletes the container once it exits. Local nodes only.
	AutoRemove bool
	// StopSignal, Tty, OpenStdin, the memory floor and log limits are local nodes only.
	StopSignal             string
	Tty                    bool
	OpenStdin              bool
	MemoryReservationBytes int64
	LogDriver              string
	LogMaxSizeBytes        int64
	LogMaxFiles            int
	// NoNewPrivilegesOff leaves no-new-privileges off in enforce mode; set only from a gated app option.
	NoNewPrivilegesOff bool
}

// Ulimit is one soft and hard resource limit.
type Ulimit struct {
	Name string
	Soft int64
	Hard int64
}

// NeedsRuntimeCapability reports whether the spec sets a runtime option an
// older agent would silently drop, so it must fail closed instead.
func (s ContainerSpec) NeedsRuntimeCapability() bool {
	return len(s.Tmpfs) > 0 || len(s.Ulimits) > 0 || s.Init || s.StopTimeoutSeconds != nil ||
		len(s.Sysctls) > 0 || len(s.CapDrop) > 0 || s.NoNewPrivilegesOff || s.PidsLimit > 0 || s.Platform != ""
}

// NeedsFilesCapability reports whether the spec carries files an agent that
// predates them would silently drop, starting the app without its config.
func (s ContainerSpec) NeedsFilesCapability() bool { return len(s.Files) > 0 }

// NeedsSecurityCapability reports whether the spec sets a field an agent that
// predates it would silently drop, weakening the container profile.
func (s ContainerSpec) NeedsSecurityCapability() bool {
	return s.UsernsMode != "" || len(s.SecurityOpt) > 0 || len(s.Devices) > 0 || s.User != "" || len(s.BindMounts) > 0
}

// RegistryAuth is a plaintext username/password pair for pulling a
// private image, resolved by the caller (internal/reconcile/application)
// from internal/secrets immediately before Create; never persisted by
// this package.
type RegistryAuth struct {
	Username string
	Password string
	// Bearer is a short-lived registry token used instead of Username and Password when the
	// built-in registry runs token auth. Never persisted or logged.
	Bearer string
}

// authConfig maps the credential to the daemon auth payload; a bearer takes the token field.
func (a *RegistryAuth) authConfig() registry.AuthConfig {
	if a.Bearer != "" {
		return registry.AuthConfig{RegistryToken: a.Bearer}
	}
	return registry.AuthConfig{Username: a.Username, Password: a.Password}
}

// NetworkAttachment is a container's non-default network attachment:
// which Docker network to join, and what DNS-resolvable alias sibling
// containers on that network can reach it by.
type NetworkAttachment struct {
	Name  string
	Alias string
	// Aliases are extra DNS names on the same endpoint, added after Alias.
	Aliases []string
}

// ImageInfo is one tagged image available locally, used to discover
// rollback candidates, per the rule that the previous N images stay
// pinned so garbage collection cannot orphan a rollback target.
type ImageInfo struct {
	Tag       string
	CreatedAt time.Time
}

// EventAction mirrors the subset of Docker container lifecycle events a
// reconciler cares about.
type EventAction string

// The lifecycle actions a reconciler can receive from Events.
const (
	EventStart EventAction = "start"
	EventDie   EventAction = "die"
	EventStop  EventAction = "stop"
	// EventKill is a signal sent to the container, which dates the start of a stop.
	EventKill EventAction = "kill"
	// EventOOM is the kernel killing the container for exceeding its memory limit.
	EventOOM EventAction = "oom"
)

// Event is a trimmed container lifecycle event from the Docker event
// stream. Reconcilers key off ContainerName, not ID, since a container's
// ID changes across recreates but the name a controller manages does not.
type Event struct {
	Action        EventAction
	ContainerName string
	Time          time.Time
	// ExitCode is meaningful only when HasExitCode is set (die events).
	ExitCode    int
	HasExitCode bool
}

// NetworkInfo is one Docker network, trimmed to what
// ListNetworksByPrefix's caller needs to decide whether it's still
// wanted.
type NetworkInfo struct {
	ID   string
	Name string
	// Labels are the network's own Docker labels, verbatim. Same
	// cross-instance-ownership purpose as ContainerState.Labels above:
	// NetworkCleanupController checks internal/spec.InstanceLabelKey
	// here before treating a matching-name network as an orphan of this
	// instance's own apps.
	Labels map[string]string
}

// ExitState is a container's exit-relevant state: whether it's still
// running, and if not, why. Deliberately its own type rather than more
// fields on ContainerState: getting OOMKilled/ExitCode requires a real
// Docker inspect call, not the ContainerList-based summary InspectByName
// and ListByPrefix already use (container.Summary carries no such
// fields), and every Runtime consumer that only ever checked
// ContainerState.Running has no reason to pay for that extra call.
type ExitState struct {
	Running   bool
	OOMKilled bool
	ExitCode  int
	// Restarting is set between a crash and Docker's restart, when Running is still true. The remote
	// agent protocol does not carry it yet.
	Restarting bool
	// RestartCount and StartedAt are zero when the transport cannot report
	// them (the remote agent protocol does not carry them yet).
	RestartCount int
	StartedAt    time.Time
	// FinishedAt is when the container last stopped; zero while running or
	// when the transport cannot report it.
	FinishedAt time.Time
}

// ExitStateInspector is an optional Runtime capability, checked via a
// type assertion rather than added to the Runtime interface itself:
// doing the latter would force every hand-written test fake across the
// reconcile packages to grow a method most of them have no use for.
// Both real transports implement it (*Client locally, internal/agent's
// GRPCTransport over the wire); a runtime lacking it just skips the
// fail-fast-on-crash check and falls back to waiting out the full
// readiness budget.
type ExitStateInspector interface {
	// InspectExitState returns the container's exit state, or (nil, nil)
	// if no such container exists, the same "not found is a valid
	// observed state" contract InspectByName documents below.
	InspectExitState(ctx context.Context, name string) (*ExitState, error)
}

// Runtime is the surface reconcile controllers are allowed to depend on.
// The real implementation (Client, in client.go) talks to the Docker
// Engine API. Tests use a hand-written fake: see nginxdemo's test file
// for the pattern every future controller's tests should follow.
type Runtime interface {
	// InspectByName returns the current state of the container with this
	// name, or (nil, nil) if no such container exists. It never returns
	// an error for "not found": that's a valid observed state, not a
	// failure.
	InspectByName(ctx context.Context, name string) (*ContainerState, error)

	// Create makes a container from spec but does not start it. Returns
	// the new container's ID.
	Create(ctx context.Context, spec ContainerSpec) (id string, err error)

	// Start starts an existing container by ID.
	Start(ctx context.Context, id string) error

	// Events streams container lifecycle events until ctx is cancelled.
	// The error channel receives at most one error (a stream failure)
	// and is then closed; the event channel is closed once the stream
	// ends for any reason.
	Events(ctx context.Context) (<-chan Event, <-chan error)

	// ListImages returns every locally-present tag under repo (e.g.
	// "levelrail/myapp"), newest first, for rollback candidate discovery.
	// An empty result and a nil error both mean "no images found", not
	// an error: a service that's never been built has no images yet.
	ListImages(ctx context.Context, repo string) ([]ImageInfo, error)

	// ListByPrefix returns every container (running or not) whose name
	// starts with prefix, for a controller to find every container
	// belonging to a service it manages, not just the one canonical name
	// nginxdemo's simpler world got away with.
	ListByPrefix(ctx context.Context, prefix string) ([]ContainerState, error)

	// Stop stops a running container, sending Signal (empty means
	// Docker's default, SIGTERM) and waiting up to timeout before
	// forcing it. A negative timeout waits indefinitely.
	Stop(ctx context.Context, id string, timeout time.Duration) error

	// Remove deletes a container. force also removes a still-running
	// one (stopping it first); without force, removing a running
	// container is an error, matching Docker's own default.
	Remove(ctx context.Context, id string, force bool) error

	// UpdateResources applies new memory, CPU, swap, and cpuset limits to
	// an already-running container in place, via the Engine API's own
	// ContainerUpdate call. Unlike every other resource-affecting change
	// a controller can want (image, env, ports, health check), this one
	// has a real live-update path: Docker itself supports adjusting a
	// running container's cgroup limits without stopping it, so a
	// reconciler can converge a resource-limit-only diff without the
	// blue-green cutover a full recreate would otherwise force.
	UpdateResources(ctx context.Context, id string, resources Resources) error

	// EnsureVolume creates a named Docker volume if it doesn't already
	// exist. Idempotent: calling it for a volume that's already present
	// is not an error, matching the Engine API's own VolumeCreate
	// semantics (creating by an existing name returns that volume
	// unchanged rather than failing).
	EnsureVolume(ctx context.Context, name string) error

	// EnsureNetwork creates a Docker bridge network named name if it
	// doesn't already exist, returning its ID either way. Idempotent:
	// inspect first, create only on a genuine miss, the same shape the
	// real implementation's ensureImage already uses for images.
	// Reconcile calls happen often (event-driven plus periodic resync),
	// so this must be safe to call on every pass, not just the first.
	EnsureNetwork(ctx context.Context, name string) (id string, err error)

	// RemoveNetwork deletes a Docker network by name. Removing a network
	// that doesn't exist is not an error: cleanup is level-triggered and
	// may run against state that's already converged.
	RemoveNetwork(ctx context.Context, name string) error

	// ListNetworksByPrefix returns every Docker network whose name
	// starts with prefix, for a reconciler to diff observed networks
	// against current desired state (internal/reconcile/application's
	// NetworkCleanupController).
	ListNetworksByPrefix(ctx context.Context, prefix string) ([]NetworkInfo, error)

	// NetworkConnect attaches containerID to network by name. Idempotent:
	// already being attached is not an error, since a reconciler calls
	// this on every pass, not just once.
	NetworkConnect(ctx context.Context, network, containerID string) error

	// NetworkDisconnect detaches containerID from network by name. Not
	// being attached is not an error, for the same level-triggered
	// reason RemoveNetwork's own doc comment gives. force matches the
	// Engine API's own NetworkDisconnect force flag: detach even if the
	// container believes it's still using that network.
	NetworkDisconnect(ctx context.Context, network, containerID string, force bool) error

	// Exec runs cmd inside the already-running container containerID and
	// returns its stdout as a stream, using the Engine API's exec
	// facility (ContainerExecCreate then ContainerExecAttach), the same.
	Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error)

	// ExecWithInput is Exec plus a stdin stream: it runs cmd inside
	// containerID exactly as Exec does (same stdout/stderr handling, same
	// exit-code-becomes-a-trailing-error contract), except cmd's stdin is.
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
}

// TTYSize is a terminal's character grid. Zero in either field means
// "let the daemon pick," the same as leaving Docker's own ConsoleSize
// unset.
type TTYSize struct {
	Rows uint16
	Cols uint16
}

// ExecTTYOptions configures one interactive exec. Cmd is required; Env
// carries the terminal's own environment (TERM above all, without which
// most full-screen programs refuse to draw).
type ExecTTYOptions struct {
	Cmd        []string
	Env        []string
	User       string
	WorkingDir string
	Size       TTYSize
}

// ExecSession is one PTY-backed exec running inside a container: Read
// yields the terminal's output (stdout and stderr merged, as a real
// terminal merges them), Write feeds its input, Resize tells the
// process its window changed, and Close ends the session.
//
// Read's trailing error carries the exec's own exit status the same way
// Runtime.Exec's does: io.EOF for a clean exit, *ExecExitError for a
// non-zero one. Close is best effort at stopping the remote process:
// the Engine API has no "kill this exec," so closing the PTY is the
// only lever, which ends a shell but cannot end a process that ignores
// its terminal hanging up.
type ExecSession interface {
	io.ReadWriteCloser
	Resize(ctx context.Context, size TTYSize) error
}

// TTYRuntime is the interactive half of Runtime's exec surface, kept
// separate because Runtime is implemented by a dozen narrow test fakes
// that have no interactive exec to offer and no reason to grow a stub
// for one. Every real implementation (docker.Client, the agent's gRPC
// transport, and the in-process transport wrapping either) implements
// both, so a caller resolving a node's Runtime type-asserts to this and
// reports "not supported on this node" if it fails.
type TTYRuntime interface {
	ExecTTY(ctx context.Context, containerID string, opts ExecTTYOptions) (ExecSession, error)
}

// LabeledNetworkEnsurer is EnsureNetwork with extra labels set on create, so a
// caller's instance label survives a runtime that is not instance-scoped itself.
type LabeledNetworkEnsurer interface {
	EnsureLabeledNetwork(ctx context.Context, name string, labels map[string]string) (id string, err error)
}

// AnonVolumeRemover is implemented by runtimes that can delete a container's
// anonymous volumes with it (docker rm -v). Named volumes are never removed.
type AnonVolumeRemover interface {
	RemoveWithVolumes(ctx context.Context, id string, force bool) error
}
