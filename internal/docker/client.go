package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/go-connections/sockets"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/mount"
	dockernetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	dockerclient "github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	"github.com/glincker/levelrail/internal/envread"
)

// Client is the real Runtime implementation, talking to the Docker Engine
// API over the local socket. It never shells out to the `docker` CLI,
// per the project's Docker Engine API only rule.
type Client struct {
	// cpuLimit caches how the host limits CPU time, see CPULimitSupport.
	cpuLimit atomic.Int32
	volSizes volumeSizeCache
	devices  sync.Map

	cli *dockerclient.Client
	// external is nil when external apps are not in use, see SetExternalApps.
	external ExternalAppSource

	extraCacheMu sync.RWMutex
	extraCache   BuildCacheAdmin
	guard        *guardTransport
	cdi          cdiCache
	// instanceLabelKey/instanceLabelValue, when both set (WithInstanceLabel),
	// are stamped onto every container and network this Client creates
	// (Create, EnsureNetwork) and used to scope every by-name lookup this
	// Client does (InspectByName, ListByPrefix) to resources this same
	// value created. Empty (the zero value, e.g. every caller before this
	// field existed and every test built with plain &Client{}) means no
	// stamping and no scoping: byte-identical to this package's behavior
	// before instance labeling existed.
	instanceLabelKey   string
	instanceLabelValue string
	// hardening is the policy Create applies; the zero value (plain
	// &Client{} in tests) has no mode and applies nothing.
	hardening HardeningConfig
	// runtime is DetectRuntimeSocket's result at construction time,
	// exposed via Runtime() for the doctor's container_runtime check.
	runtime RuntimeInfo
	// host, when set (WithHost), is dialed instead of runtime.Host.
	host     string
	declarer CreateDeclarer
	// pool, when set, makes EnsureNetwork assign explicit subnets.
	pool  *NetworkPool
	alloc poolAllocator
	// identMu guards the cached engine-identity probe isPodman fills in.
	identMu     sync.Mutex
	identKnown  bool
	identPodman bool
	stop        chan struct{}
	close       sync.Once
}

// ClientOption configures optional Client behavior at construction time.
type ClientOption func(*Client)

// WithInstanceLabel makes every resource this Client creates carry the
// Docker label key=value, and scopes this Client's own by-name lookups
// to resources carrying it. Callers pass internal/spec.InstanceLabelKey
// as key and store.GetOrCreateInstanceID's result as value, following
// the same "pass the resolved value in, don't import that package here"
// convention internal/reconcile/application.WithNetworkPrefix already
// establishes for brand.ShortName: this package stays spec- and store-
// agnostic. See InstanceLabelKey's own doc comment for why this exists:
// two control-plane instances can share one Docker daemon, and without
// this, one's cleanup pass can't tell its own resources from the
// other's.
func WithInstanceLabel(key, value string) ClientOption {
	return func(c *Client) {
		c.instanceLabelKey = key
		c.instanceLabelValue = value
	}
}

// NewClient builds a Client from the standard Docker environment
// (DOCKER_HOST, DOCKER_CERT_PATH, etc.), negotiating API version against
// whatever daemon is actually running rather than pinning one.
// APP_CONTAINER_RUNTIME_SOCKET, when set, takes precedence over
// DOCKER_HOST for the connection itself (DetectRuntimeSocket applies the
// same precedence when only reporting, not connecting).
func NewClient(opts ...ClientOption) (*Client, error) {
	runtime := DetectRuntimeSocket(os.LookupEnv)
	hardening, herr := HardeningFromEnv(runtime)
	logHardeningEnv(herr)
	c := &Client{hardening: hardening, runtime: runtime, pool: poolFromEnv(os.LookupEnv, runtime.Kind)}
	for _, opt := range opts {
		opt(c)
	}
	dockerOpts := []dockerclient.Opt{dockerclient.FromEnv}
	switch {
	case c.host != "":
		dockerOpts = append(dockerOpts, dockerclient.WithHost(c.host))
	case ConnectHost(runtime, goruntime.GOOS) != "":
		dockerOpts = append(dockerOpts, dockerclient.WithHost(runtime.Host))
	}
	probe, err := dockerclient.New(dockerOpts...)
	if err != nil {
		return nil, fmt.Errorf("docker: new client: %w", err)
	}
	base, err := engineTransport(probe.DaemonHost())
	_ = probe.Close()
	if err != nil {
		return nil, fmt.Errorf("docker: new client: %w", err)
	}
	guard := &guardTransport{base: base, timeout: envread.Duration(envCallTimeout, defaultCallTimeout)}
	hc := &http.Client{Transport: guard, CheckRedirect: dockerclient.CheckRedirect}
	cli, err := dockerclient.New(append(dockerOpts, dockerclient.WithHTTPClient(hc))...)
	if err != nil {
		return nil, fmt.Errorf("docker: new client: %w", err)
	}
	c.cli = cli
	c.guard = guard
	c.stop = make(chan struct{})
	negotiateUpFront(cli, envread.Duration(envBootTimeout, defaultBootTimeout), c.stop)
	return c, nil
}

// engineTransport dials host the way the SDK's own default transport does.
func engineTransport(host string) (*http.Transport, error) {
	u, err := dockerclient.ParseHostURL(host)
	if err != nil {
		return nil, err
	}
	// An idle socket costs goroutines here and in the guard, and redialing a local socket is cheap.
	t := &http.Transport{MaxIdleConns: 6, IdleConnTimeout: envread.Duration(envIdleConnTimeout, defaultIdleConnTimeout)}
	if err := sockets.ConfigureTransport(t, u.Scheme, u.Host); err != nil {
		return nil, err
	}
	return t, nil
}

func (c *Client) containerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	res, err := c.cli.ContainerInspect(ctx, id, dockerclient.ContainerInspectOptions{})
	return res.Container, err
}

func (c *Client) containerList(ctx context.Context, opts dockerclient.ContainerListOptions) ([]container.Summary, error) {
	res, err := c.cli.ContainerList(ctx, opts)
	return res.Items, err
}

func (c *Client) networkInspect(ctx context.Context, name string) (dockernetwork.Inspect, error) {
	res, err := c.cli.NetworkInspect(ctx, name, dockerclient.NetworkInspectOptions{})
	return res.Network, err
}

func (c *Client) networkList(ctx context.Context, opts dockerclient.NetworkListOptions) ([]dockernetwork.Summary, error) {
	res, err := c.cli.NetworkList(ctx, opts)
	return res.Items, err
}

func (c *Client) volumeInspect(ctx context.Context, name string) (volume.Volume, error) {
	res, err := c.cli.VolumeInspect(ctx, name, dockerclient.VolumeInspectOptions{})
	return res.Volume, err
}

func (c *Client) daemonInfo(ctx context.Context) (system.Info, error) {
	res, err := c.cli.Info(ctx, dockerclient.InfoOptions{})
	return res.Info, err
}

// legacyAPI is the last API version that lists build cache records under BuildCache and
// still reports a container-wide MAC address.
const legacyAPI = "1.51"

// legacyGet reads path as raw JSON, at legacyAPI when the engine speaks a newer version.
func (c *Client) legacyGet(ctx context.Context, path string) ([]byte, error) {
	if c.guard == nil {
		return nil, errors.New("docker: no transport for a raw read")
	}
	base := "http://docker"
	if host, ok := strings.CutPrefix(c.cli.DaemonHost(), "tcp://"); ok {
		base = "http://" + host
	}
	version := c.cli.ClientVersion()
	if versions.GreaterThan(version, legacyAPI) {
		version = legacyAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v"+version+path, nil)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Transport: c.guard, CheckRedirect: dockerclient.CheckRedirect}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker: raw read answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// containerBasics are the fields read from an inspect the SDK types cannot decode,
// such as one with a port range as a key.
type containerBasics struct {
	ID     string `json:"Id"`
	Name   string
	State  struct{ Status string }
	Config struct {
		Labels     map[string]string
		MacAddress string
	}
}

func (c *Client) containerBasics(ctx context.Context, id string) (containerBasics, error) {
	var b containerBasics
	raw, err := c.legacyGet(ctx, "/containers/"+url.PathEscape(id)+"/json")
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, err
	}
	if b.ID == "" {
		return b, errors.New("docker: the engine returned a container without an id")
	}
	return b, nil
}

// addrString is "" for an unset address, where netip prints "invalid IP".
func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

// parseAddrs parses every address, so a bad one fails before the container is created.
func parseAddrs(in []string) ([]netip.Addr, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]netip.Addr, 0, len(in))
	for _, s := range in {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("invalid IP address %q: %w", s, err)
		}
		out = append(out, a)
	}
	return out, nil
}

// UnresponsiveSince reports when the daemon stopped answering, zero while it answers.
func (c *Client) UnresponsiveSince() time.Time {
	if c.guard == nil {
		return time.Time{}
	}
	return c.guard.unresponsiveSince()
}

// Runtime reports which container engine and privilege mode this Client
// is likely talking to. Consumed by GET /api/v1/system/doctor's
// container_runtime check through a narrow, consumer-defined interface,
// the same pattern ServerVersion's engineVersioner already establishes in
// internal/api.
func (c *Client) Runtime() RuntimeInfo {
	return c.runtime
}

// hasInstanceLabel reports whether WithInstanceLabel configured this
// Client, the guard every stamping/scoping call site below checks first.
func (c *Client) hasInstanceLabel() bool {
	return c.instanceLabelKey != "" && c.instanceLabelValue != ""
}

// instanceLabelFilter adds this Client's own instance label as a Docker
// Engine API list filter, when configured, scoping f to only resources
// this instance created. A no-op otherwise, so callers can always call
// this unconditionally.
func (c *Client) instanceLabelFilter(f dockerclient.Filters) {
	if c.hasInstanceLabel() {
		f.Add("label", c.instanceLabelKey+"="+c.instanceLabelValue)
	}
}

// withInstanceLabel merges this Client's own instance label into labels,
// when configured, returning labels unchanged (nil included) otherwise.
// Used by Create and EnsureNetwork so every resource this Client creates
// carries it, without every caller of ContainerSpec.Labels needing to
// know this Client is instance-scoped at all.
func (c *Client) withInstanceLabel(labels map[string]string) map[string]string {
	if !c.hasInstanceLabel() {
		return labels
	}
	out := make(map[string]string, len(labels)+1)
	for k, v := range labels {
		out[k] = v
	}
	out[c.instanceLabelKey] = c.instanceLabelValue
	return out
}

// Close releases the underlying HTTP transport.
func (c *Client) Close() error {
	if c.stop != nil {
		c.close.Do(func() { close(c.stop) })
	}
	return c.cli.Close()
}

// Ping is a thin liveness check against the Docker daemon, wrapping the
// underlying SDK client's own Ping. Deliberately a method on the
// concrete *Client, not a new Runtime method: Runtime has 6+ fake
// implementations across internal/reconcile's controllers and
// internal/agent's test files, plus the real client here and the
// agent-side remote transport, so adding a method there would ripple
// into all of them for the sake of one read-only health signal that
// GET /api/v1/system/status needs. internal/api.DockerPinger is the
// narrow interface that actually consumes this, satisfied structurally
// by *Client alone.
func (c *Client) Ping(ctx context.Context) error {
	if _, err := c.cli.Ping(withExplicitPing(ctx), dockerclient.PingOptions{}); err != nil {
		return fmt.Errorf("docker: ping: %w", err)
	}
	return nil
}

// ServerVersion returns the Docker Engine version string the daemon reports.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	v, err := c.cli.ServerVersion(ctx, dockerclient.ServerVersionOptions{})
	if err != nil {
		return "", fmt.Errorf("docker: server version: %w", err)
	}
	return v.Version, nil
}

// LiveRestorePosture reports whether the daemon keeps containers running
// across its own restart, and whether it is in swarm mode (where the
// option does not apply).
func (c *Client) LiveRestorePosture(ctx context.Context) (liveRestore, swarm bool, err error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return false, false, fmt.Errorf("docker: info: %w", err)
	}
	return info.LiveRestoreEnabled, info.Swarm.LocalNodeState == "active", nil
}

// EngineIdentity asks the daemon who it is (/version, then /info for the
// OS string), so the doctor can tell Podman and desktop runtimes apart.
func (c *Client) EngineIdentity(ctx context.Context) (EngineIdentity, error) {
	v, err := c.cli.ServerVersion(ctx, dockerclient.ServerVersionOptions{})
	if err != nil {
		return EngineIdentity{}, fmt.Errorf("docker: engine identity: %w", err)
	}
	id := EngineIdentity{PlatformName: v.Platform.Name}
	for _, comp := range v.Components {
		id.Components = append(id.Components, comp.Name)
	}
	if info, err := c.daemonInfo(ctx); err == nil {
		id.OperatingSystem = info.OperatingSystem
	}
	return id, nil
}

// TestRegistryAuth asks the daemon to authenticate against host with
// username/password, the daemon's own `docker login`-equivalent check,
// without pulling anything. Same narrow-interface-on-the-concrete-type
// reasoning as Ping above: internal/api.RegistryAuthTester is the
// consumer boundary, satisfied structurally by *Client alone.
func (c *Client) TestRegistryAuth(ctx context.Context, host, username, password string) error {
	_, err := c.cli.RegistryLogin(ctx, dockerclient.RegistryLoginOptions{
		ServerAddress: host,
		Username:      username,
		Password:      password,
	})
	if err != nil {
		return fmt.Errorf("docker: registry login %q: %w", host, err)
	}
	return nil
}

// InspectByName implements Runtime. Scoped to this Client's own instance
// label when WithInstanceLabel configured one (every real caller looks
// up an exact, platform-derived name this same instance's own desired
// state produced, e.g. application.ContainerName's result, so this never
// hides a container a legitimate caller actually wants): a name-only
// match on a Docker daemon shared by more than one control-plane
// instance could otherwise resolve to another instance's container by
// the same name and start operating on it (exec, live resource updates,
// restart-in-place), see internal/spec.InstanceLabelKey's own doc
// comment.
func (c *Client) InspectByName(ctx context.Context, name string) (*ContainerState, error) {
	f := make(dockerclient.Filters)
	f.Add("name", "^/"+name+"$") // anchored: Docker's name filter is a substring match otherwise
	c.instanceLabelFilter(f)
	summaries, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list containers named %q: %w", name, err)
	}
	if len(summaries) == 0 {
		return nil, nil
	}
	state := toContainerState(ctx, summaries[0])
	if !state.Running {
		state.ConfiguredPorts = c.configuredPorts(ctx, state.ID)
	}
	return state, nil
}

// configuredPorts reads PortBindings from a full inspect. Best-effort: nil
// means unknown, which callers treat as not drifted.
func (c *Client) configuredPorts(ctx context.Context, id string) []PortBinding {
	resp, err := c.containerInspect(ctx, id)
	if err != nil || resp.HostConfig == nil {
		return nil
	}
	var out []PortBinding
	for port, bindings := range resp.HostConfig.PortBindings {
		for _, b := range bindings {
			hp, _ := strconv.Atoi(b.HostPort)
			out = append(out, PortBinding{ContainerPort: int(port.Num()), HostPort: hp, HostIP: addrString(b.HostIP), Protocol: string(port.Proto())})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ContainerPort != out[j].ContainerPort {
			return out[i].ContainerPort < out[j].ContainerPort
		}
		return out[i].HostIP < out[j].HostIP
	})
	return out
}

// InspectExitState implements ExitStateInspector. Unlike InspectByName,
// this calls the real container-inspect endpoint (ContainerList's
// Summary shape carries no OOMKilled/ExitCode field at all), so it costs
// one extra round trip a caller should only pay for when it actually
// needs to tell "still starting" apart from "already exited or
// OOM-killed."
func (c *Client) InspectExitState(ctx context.Context, name string) (*ExitState, error) {
	resp, err := c.containerInspect(ctx, name)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("docker: inspect %q: %w", name, err)
	}
	if resp.State == nil {
		return nil, nil
	}
	started, _ := time.Parse(time.RFC3339Nano, resp.State.StartedAt)
	var finished time.Time
	if !resp.State.Running {
		finished, _ = time.Parse(time.RFC3339Nano, resp.State.FinishedAt)
	}
	return &ExitState{
		FinishedAt:   finished,
		Running:      resp.State.Running,
		Restarting:   resp.State.Restarting,
		OOMKilled:    resp.State.OOMKilled,
		ExitCode:     resp.State.ExitCode,
		RestartCount: resp.RestartCount,
		StartedAt:    started,
	}, nil
}

// ContainerStopSignal is the signal name is stopped with, "" for the default.
func (c *Client) ContainerStopSignal(ctx context.Context, name string) (string, error) {
	resp, err := c.containerInspect(ctx, name)
	if err != nil {
		return "", fmt.Errorf("docker: inspect %q: %w", name, err)
	}
	if resp.Config == nil {
		return "", nil
	}
	return resp.Config.StopSignal, nil
}

// ListByPrefix implements Runtime. Deliberately NOT scoped to this
// Client's own instance label, unlike InspectByName: GET
// /api/v1/system/containers (internal/api's handleListContainers) calls
// this with an empty prefix specifically to show every container on the
// box "whether or not Levelrail manages it" (that handler's own doc
// comment), a legitimate use this method must not break. Every
// ownership-sensitive caller (internal/reconcile/application's
// staleContainers) instead reads the returned ContainerState.Labels
// itself and applies its own instance check on top of the name-prefix
// match, the same "list broadly, filter narrowly at the call site"
// split NetworkInfo.Labels/NetworkCleanupController use for networks.
func (c *Client) ListByPrefix(ctx context.Context, prefix string) ([]ContainerState, error) {
	f := make(dockerclient.Filters)
	f.Add("name", "^/"+prefix) // no trailing $: prefix match, not exact
	summaries, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list containers with prefix %q: %w", prefix, err)
	}
	summaries = withoutHolders(summaries)
	if prefix != "" {
		// A lookup by app name must not pick up an external stack that shares the prefix.
		if summaries, err = c.withoutExternal(ctx, summaries); err != nil {
			return nil, err
		}
	}
	if len(summaries) == 0 {
		return nil, nil
	}
	out := make([]ContainerState, 0, len(summaries))
	for _, s := range summaries {
		out = append(out, *toContainerState(ctx, s))
	}
	return out, nil
}

func toContainerState(ctx context.Context, s container.Summary) *ContainerState {
	name := ""
	if len(s.Names) > 0 {
		name = strings.TrimPrefix(s.Names[0], "/")
	}
	var created time.Time
	if s.Created > 0 {
		created = time.Unix(s.Created, 0).UTC()
	}
	return &ContainerState{
		ID:       s.ID,
		Name:     name,
		Image:    requestedImage(ctx, s.Labels, s.Image),
		ImageID:  s.ImageID,
		Created:  created,
		Running:  s.State == "running",
		Paused:   s.State == "paused",
		Health:   healthFromStatus(s.Status),
		Ports:    observedPorts(s.Ports),
		Labels:   s.Labels,
		Networks: summaryNetworks(s),
	}
}

func summaryNetworks(s container.Summary) []ContainerNetwork {
	if s.NetworkSettings == nil || len(s.NetworkSettings.Networks) == 0 {
		return nil
	}
	out := make([]ContainerNetwork, 0, len(s.NetworkSettings.Networks))
	for name, ep := range s.NetworkSettings.Networks {
		n := ContainerNetwork{Name: name}
		if ep != nil {
			n.IPAddress = addrString(ep.IPAddress)
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func observedPorts(ports []container.PortSummary) []PortBinding {
	// Docker reports one entry per (IP, port) combination: a container
	// created with no explicit HostIP (every container before
	// migrations/0103_service_bind_address.sql and 0099's own database
	// counterpart) binds both address families, so it typically appears
	// twice, once for the IPv4 wildcard and once for IPv6. Kept as
	// distinct bindings now that HostIP is tracked, not deduped away:
	// internal/reconcile/database's portsMatch needs the real, complete
	// set to detect drift when an already-running container's implicit
	// dual-stack bind no longer matches this platform's new, always-
	// explicit single-address one.
	seen := make(map[PortBinding]bool, len(ports))
	var out []PortBinding
	for _, p := range ports {
		if p.PublicPort == 0 {
			continue // exposed but not published to a host port, nothing for a caller to route to
		}
		binding := PortBinding{
			ContainerPort: int(p.PrivatePort),
			HostPort:      int(p.PublicPort),
			HostIP:        addrString(p.IP),
			Protocol:      p.Type,
		}
		if seen[binding] {
			continue
		}
		seen[binding] = true
		out = append(out, binding)
	}
	return out
}

// Create implements Runtime.
func (c *Client) Create(ctx context.Context, spec ContainerSpec) (string, error) {
	if err := refuseReservedNetwork(spec); err != nil {
		return "", err
	}
	if err := c.ensureImagePlatform(ctx, spec.Image, spec.RegistryAuth, spec.ForcePull, spec.OnPull, spec.Platform); err != nil {
		return "", err
	}

	exposedPorts, portBindings, err := toDockerPorts(spec.Ports)
	if err != nil {
		return "", fmt.Errorf("docker: create container %q: %w", spec.Name, err)
	}
	if _, err := parseAddrs(spec.DNS); err != nil {
		return "", fmt.Errorf("docker: create container %q: dns: %w", spec.Name, err)
	}

	if spec.IODevice == "" && spec.Resources != nil && (spec.Resources.IOReadBps > 0 || spec.Resources.IOWriteBps > 0) {
		// An unresolvable device only skips the IO caps, it never blocks the deploy.
		if root, rerr := c.DockerRootDir(ctx); rerr == nil {
			spec.IODevice = blockDeviceFor(root)
		}
	}
	hostConfig := buildHostConfig(spec, portBindings)
	if spec.GPU != nil {
		c.attachGPU(ctx, hostConfig, *spec.GPU)
	}
	c.hardening.apply(hostConfig, spec)
	c.hardening.applyReadOnlyRootfs(hostConfig, spec)
	applyRuntimeOptions(hostConfig, spec)
	c.hardening.clampTenantPids(hostConfig, spec)
	c.labelImageVolumes(ctx, spec.Image, hostConfig)
	c.weightCPULimit(ctx, spec.Name, &hostConfig.Resources)

	runImage := c.runRef(ctx, spec.Image)
	labels := mirrorLabels(c.workloadLabels(spec.Labels), spec.Image, runImage)
	var secrets *stagedSecrets
	var secretSources []string
	if len(spec.SecretFiles) > 0 {
		if secrets, err = c.stageSecretFiles(ctx, spec); err != nil {
			return "", fmt.Errorf("docker: create container %q: %w", spec.Name, err)
		}
		secretSources = secrets.sources
		hostConfig.Mounts = append(hostConfig.Mounts, secrets.mounts...)
		if labels == nil {
			labels = map[string]string{}
		}
		labels[secretDirLabel] = secrets.dir
	}
	release := c.declare(spec, secretSources...)
	defer release()
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: &container.Config{
			Image:        runImage,
			ExposedPorts: exposedPorts,
			Env:          toDockerEnv(spec.Env),
			Labels:       labels,
			Cmd:          spec.Command,
			Entrypoint:   spec.Entrypoint,
			User:         spec.User,
			WorkingDir:   spec.WorkingDir,
			StopTimeout:  spec.StopTimeoutSeconds,
			StopSignal:   spec.StopSignal,
			Tty:          spec.Tty,
			OpenStdin:    spec.OpenStdin,
		},
		HostConfig:       hostConfig,
		NetworkingConfig: toNetworkingConfig(spec.Network),
		Platform:         parsePlatform(spec.Platform),
		Name:             spec.Name,
	})
	if err != nil {
		secrets.discard()
		return "", fmt.Errorf("docker: create container %q: %w", spec.Name, err)
	}
	if secrets != nil {
		if err := c.ownSecretFiles(ctx, resp.ID, spec, secrets); err != nil {
			c.removeQuietly(resp.ID)
			secrets.discard()
			return "", fmt.Errorf("docker: create container %q: %w", spec.Name, err)
		}
		sweepSecretDirs(SecretFilesDir(), spec.Name, secrets.dir)
	}
	if err := c.chownFreshVolumes(ctx, resp.ID, spec.Image, spec.User, spec.Volumes); err != nil {
		slog.Warn("docker: could not fix ownership of a new volume for a non-root image", slog.String("container", spec.Name), slog.String("error", err.Error()))
	}
	if len(spec.Files) > 0 {
		if err := c.writeFilesBeforeStart(ctx, resp.ID, spec.Files); err != nil {
			c.removeQuietly(resp.ID)
			secrets.discard()
			return "", fmt.Errorf("docker: create container %q: %w", spec.Name, err)
		}
	}
	return resp.ID, nil
}

// toNetworkingConfig builds the ContainerCreate NetworkingConfig argument
// from n. nil (Docker's default "bridge" network, byte-identical to
// every container created before ContainerSpec.Network existed) when n
// is nil or has no name.
func toNetworkingConfig(n *NetworkAttachment) *dockernetwork.NetworkingConfig {
	if n == nil || n.Name == "" {
		return nil
	}
	endpoint := &dockernetwork.EndpointSettings{}
	if n.Alias != "" {
		endpoint.Aliases = []string{n.Alias}
	}
	for _, a := range n.Aliases {
		if a != "" && a != n.Alias {
			endpoint.Aliases = append(endpoint.Aliases, a)
		}
	}
	return &dockernetwork.NetworkingConfig{
		EndpointsConfig: map[string]*dockernetwork.EndpointSettings{
			n.Name: endpoint,
		},
	}
}

// EnsureNetwork implements Runtime.
func (c *Client) EnsureNetwork(ctx context.Context, name string) (string, error) {
	return c.EnsureLabeledNetwork(ctx, name, nil)
}

// EnsureLabeledNetwork implements LabeledNetworkEnsurer; an existing network keeps its labels.
func (c *Client) EnsureLabeledNetwork(ctx context.Context, name string, extra map[string]string) (string, error) {
	inspect, err := c.networkInspect(ctx, name)
	if err == nil {
		return inspect.ID, nil
	}
	if !cerrdefs.IsNotFound(err) {
		return "", fmt.Errorf("docker: inspect network %q: %w", name, err)
	}

	labels := mergeNetworkLabels(c.networkLabels(name), extra)
	if c.pool != nil {
		id, err := c.alloc.create(ctx, c.cli, *c.pool, name, labels)
		if err != nil {
			return "", fmt.Errorf("docker: create network %q: %w", name, err)
		}
		return id, nil
	}
	resp, err := c.cli.NetworkCreate(ctx, name, dockerclient.NetworkCreateOptions{Driver: "bridge", Labels: labels})
	if err != nil {
		if IsPoolExhausted(err) {
			return "", &PoolExhaustedError{Daemon: true, InUse: c.countNetworks(ctx)}
		}
		return "", fmt.Errorf("docker: create network %q: %w", name, err)
	}
	return resp.ID, nil
}

// mergeNetworkLabels lets a caller add labels while this Client's own instance labels still win.
func mergeNetworkLabels(own, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return own
	}
	out := make(map[string]string, len(own)+len(extra))
	for k, v := range extra {
		out[k] = v
	}
	for k, v := range own {
		out[k] = v
	}
	return out
}

func (c *Client) countNetworks(ctx context.Context) int {
	nets, err := c.networkList(ctx, dockerclient.NetworkListOptions{})
	if err != nil {
		return 0
	}
	return len(nets)
}

// ErrNetworkInUse means a network was kept because a container this
// platform does not manage is still attached to it.
var ErrNetworkInUse = errors.New("network has containers attached that this platform does not manage")

// ErrNodeSlow marks a lookup that a remote node did not answer in time: a
// transient state the caller retries, never a verdict on the app.
var ErrNodeSlow = errors.New("agent: node is not answering in time")

// IsNetworkInUse reports whether err is ErrNetworkInUse, also after the
// agent transport flattened it to a string.
func IsNetworkInUse(err error) bool {
	return err != nil && (errors.Is(err, ErrNetworkInUse) || strings.Contains(err.Error(), ErrNetworkInUse.Error()))
}

// IsNoSuchContainer reports a stop or remove that found the container already gone,
// including one that crossed the agent transport as text.
func IsNoSuchContainer(err error) bool {
	return err != nil && (cerrdefs.IsNotFound(err) || strings.Contains(err.Error(), "No such container"))
}

// RemoveNetwork implements Runtime. It force-disconnects only containers this
// platform manages (a referenced database has no other way to get detached)
// and keeps the network with ErrNetworkInUse when any other container is attached.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	return c.removeNetwork(ctx, name, true)
}

// managedEndpoint reports whether a container attached to a network belongs to
// this platform (and to this instance, when instance labels are configured).
func (c *Client) managedEndpoint(ctx context.Context, containerID string) (managed, gone bool, err error) {
	resp, err := c.containerInspect(ctx, containerID)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, true, nil
		}
		return false, false, fmt.Errorf("docker: inspect container %q attached to network: %w", containerID, err)
	}
	var labels map[string]string
	if resp.Config != nil {
		labels = resp.Config.Labels
	}
	if c.hasInstanceLabel() {
		return labels[c.instanceLabelKey] == c.instanceLabelValue, false, nil
	}
	return labels[containerAppLabel] != "", false, nil
}

func (c *Client) removeNetwork(ctx context.Context, name string, onlyManaged bool) error {
	inspect, err := c.networkInspect(ctx, name)
	if err == nil && onlyManaged {
		for containerID := range inspect.Containers {
			managed, gone, mErr := c.managedEndpoint(ctx, containerID)
			if mErr != nil {
				return mErr
			}
			if !managed && !gone {
				return fmt.Errorf("docker: keep network %q (container %q attached): %w", name, containerID, ErrNetworkInUse)
			}
		}
	}
	if err == nil {
		for containerID := range inspect.Containers {
			if _, dErr := c.cli.NetworkDisconnect(ctx, name, dockerclient.NetworkDisconnectOptions{Container: containerID, Force: true}); dErr != nil && !cerrdefs.IsNotFound(dErr) {
				return fmt.Errorf("docker: disconnect %q before removing network %q: %w", containerID, name, dErr)
			}
		}
	} else if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("docker: inspect network %q before remove: %w", name, err)
	}

	if _, err := c.cli.NetworkRemove(ctx, name, dockerclient.NetworkRemoveOptions{}); err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("docker: remove network %q: %w", name, err)
	}
	return nil
}

// NetworkConnect implements Runtime. Inspects first (the same
// idempotency shape EnsureNetwork already uses) so a container already
// attached is a no-op, not an error from Docker's own "endpoint already
// exists" response. inspect.Containers is keyed by container ID
// regardless of what identifier the caller passed in (connectReferencedDatabases
// passes a name), so the membership check matches on both the map key
// and each entry's own Name field, confirmed live: a name-keyed-only
// check let a real "already exists" error through on the second call.
func (c *Client) NetworkConnect(ctx context.Context, name, containerID string) error {
	return c.connectNetwork(ctx, name, containerID, nil)
}

// NetworkConnectAliased implements NetworkAliasRuntime.
func (c *Client) NetworkConnectAliased(ctx context.Context, name, containerID string, aliases []string) error {
	return c.connectNetwork(ctx, name, containerID, &dockernetwork.EndpointSettings{Aliases: aliases})
}

// NetworkAliases implements NetworkAliasRuntime.
func (c *Client) NetworkAliases(ctx context.Context, name, containerID string) ([]string, error) {
	resp, err := c.containerInspect(ctx, containerID)
	if err != nil {
		return nil, fmt.Errorf("docker: inspect container %q for aliases on %q: %w", containerID, name, err)
	}
	if resp.NetworkSettings == nil || resp.NetworkSettings.Networks[name] == nil {
		return nil, nil
	}
	return resp.NetworkSettings.Networks[name].Aliases, nil
}

// ContainerNetworks returns every network containerID is on, with its aliases there.
func (c *Client) ContainerNetworks(ctx context.Context, containerID string) ([]ContainerNetworkDetail, error) {
	resp, err := c.containerInspect(ctx, containerID)
	if err != nil {
		return nil, fmt.Errorf("docker: inspect container %q for its networks: %w", containerID, err)
	}
	if resp.NetworkSettings == nil {
		return nil, nil
	}
	return networkDetails(resp.NetworkSettings.Networks), nil
}

func (c *Client) connectNetwork(ctx context.Context, name, containerID string, settings *dockernetwork.EndpointSettings) error {
	inspect, err := c.networkInspect(ctx, name)
	if err != nil {
		return fmt.Errorf("docker: inspect network %q before connect: %w", name, err)
	}
	// The inspected name also catches a caller that passed the network ID.
	if IsReservedNetwork(name) || IsReservedNetwork(inspect.Name) {
		return fmt.Errorf("docker: connect %q to network %q: %w", containerID, name, ErrReservedNetwork)
	}
	if alreadyConnected(inspect.Containers, containerID) {
		return nil
	}
	if _, err := c.cli.NetworkConnect(ctx, name, dockerclient.NetworkConnectOptions{Container: containerID, EndpointConfig: settings}); err != nil {
		if cerrdefs.IsConflict(err) || cerrdefs.IsAlreadyExists(err) || strings.Contains(err.Error(), "already exists in network") {
			return nil
		}
		return fmt.Errorf("docker: connect %q to network %q: %w", containerID, name, err)
	}
	return nil
}

// alreadyConnected reports whether id (a container ID or name) appears
// as either the map key or the Name field of any entry in containers,
// NetworkInspect's own Containers map.
func alreadyConnected(containers map[string]dockernetwork.EndpointResource, id string) bool {
	if _, ok := containers[id]; ok {
		return true
	}
	for containerID, ep := range containers {
		if containerID == id || ep.Name == id {
			return true
		}
	}
	return false
}

// NetworkDisconnect implements Runtime. Not being attached is not an
// error, the same level-triggered reasoning RemoveNetwork's own doc
// comment gives. Confirmed live that the daemon's actual "not connected"
// response isn't classified as cerrdefs.IsNotFound (it comes back as a
// 403, the same status the "already exists" case on the connect side
// uses), so this also falls back to a substring match on its exact
// wording, the same defensive shape NetworkConnect's own fallback uses.
func (c *Client) NetworkDisconnect(ctx context.Context, name, containerID string, force bool) error {
	if _, err := c.cli.NetworkDisconnect(ctx, name, dockerclient.NetworkDisconnectOptions{Container: containerID, Force: force}); err != nil {
		if cerrdefs.IsNotFound(err) || strings.Contains(err.Error(), "is not connected to network") {
			return nil
		}
		return fmt.Errorf("docker: disconnect %q from network %q: %w", containerID, name, err)
	}
	return nil
}

// ListNetworksByPrefix implements Runtime. Deliberately NOT scoped to
// this Client's own instance label, same reasoning ListByPrefix's own
// doc comment gives for containers: this returns every matching network
// regardless of who created it, and NetworkCleanupController (the one
// caller today) applies its own instance check against the returned
// NetworkInfo.Labels before treating anything as orphaned.
func (c *Client) ListNetworksByPrefix(ctx context.Context, prefix string) ([]NetworkInfo, error) {
	f := make(dockerclient.Filters)
	f.Add("name", prefix) // Docker's network name filter is a substring match; narrowed by the prefix check below
	networks, err := c.networkList(ctx, dockerclient.NetworkListOptions{Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list networks with prefix %q: %w", prefix, err)
	}

	out := make([]NetworkInfo, 0, len(networks))
	for _, n := range networks {
		if !strings.HasPrefix(n.Name, prefix) {
			continue
		}
		out = append(out, NetworkInfo{ID: n.ID, Name: n.Name, Labels: n.Labels})
	}
	return out, nil
}

// buildHostConfig turns spec plus its already-computed port bindings into
// the container.HostConfig Create passes to the Engine API. Factored out
// of Create so its own now-linear body isn't cluttered by this
// construction, and so a future caller (none today) could reuse the same
// spec-to-HostConfig mapping without duplicating it.
func buildHostConfig(spec ContainerSpec, portBindings dockernetwork.PortMap) *container.HostConfig {
	hostConfig := &container.HostConfig{
		PortBindings: portBindings,
		// Explicitly "no": the reconciler, not Docker, decides whether a
		// dead container comes back. See ContainerSpec's doc comment.
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		Mounts:        append(toDockerMounts(spec.Volumes), toDockerBindMounts(spec.BindMounts)...),
	}
	if spec.Resources != nil {
		hostConfig.Resources = container.Resources{
			Memory:     spec.Resources.MemoryBytes,
			NanoCPUs:   spec.Resources.NanoCPUs,
			MemorySwap: spec.Resources.SwapMemoryBytes,
			CpusetCpus: spec.Resources.CPUSetCPUs,
		}
		applyIOLimits(hostConfig, spec.Resources, spec.IODevice)
	}
	applyLogRotation(hostConfig, currentLogRotation())
	if spec.CPUShares > 0 {
		hostConfig.CPUShares = spec.CPUShares
	}
	if spec.OomScoreAdj != 0 {
		hostConfig.OomScoreAdj = spec.OomScoreAdj
	}
	if spec.PidsLimit > 0 {
		limit := spec.PidsLimit
		hostConfig.PidsLimit = &limit
	}
	if shm := effectiveShmSize(spec); shm > 0 {
		hostConfig.ShmSize = shm
	}
	if spec.GPU != nil {
		hostConfig.DeviceRequests = []container.DeviceRequest{toDeviceRequest(*spec.GPU)}
	}
	// Create rejected unparsable servers already.
	if dns, err := parseAddrs(spec.DNS); err == nil {
		hostConfig.DNS = dns
	}
	if len(spec.ExtraHosts) > 0 {
		hostConfig.ExtraHosts = spec.ExtraHosts
	}
	if len(spec.CapAdd) > 0 {
		hostConfig.CapAdd = spec.CapAdd
	}
	if spec.NetworkMode != "" {
		hostConfig.NetworkMode = container.NetworkMode(spec.NetworkMode)
	}
	if spec.UsernsMode != "" {
		hostConfig.UsernsMode = container.UsernsMode(spec.UsernsMode)
	}
	if len(spec.SecurityOpt) > 0 {
		hostConfig.SecurityOpt = append(hostConfig.SecurityOpt, spec.SecurityOpt...)
	}
	for _, d := range spec.Devices {
		hostConfig.Devices = append(hostConfig.Devices, toDeviceMapping(d))
	}
	hostConfig.AutoRemove = spec.AutoRemove
	if spec.RestartPolicy != "" {
		hostConfig.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyMode(spec.RestartPolicy)}
	}
	if spec.Hardened {
		hostConfig.ReadonlyRootfs = true
		hostConfig.Tmpfs = map[string]string{"/tmp": hardenedTmpfsOpts}
	}
	return hostConfig
}

// DeviceInspector reports the device nodes a container was created with.
type DeviceInspector interface {
	InspectDevices(ctx context.Context, id string) ([]string, error)
}

// InspectDevices returns the in-container paths of HostConfig.Devices. They are fixed
// for a container's lifetime, so each ID is read once.
func (c *Client) InspectDevices(ctx context.Context, id string) ([]string, error) {
	if v, ok := c.devices.Load(id); ok {
		return v.([]string), nil
	}
	resp, err := c.containerInspect(ctx, id)
	if cerrdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("docker: inspect devices of %q: %w", id, err)
	}
	var out []string
	if resp.HostConfig != nil {
		for _, d := range resp.HostConfig.Devices {
			out = append(out, d.PathInContainer)
		}
	}
	c.devices.Store(id, out)
	return out, nil
}

// toDeviceMapping parses "host[:container[:perms]]"; perms default to rwm.
func toDeviceMapping(d string) container.DeviceMapping {
	parts := strings.SplitN(d, ":", 3)
	m := container.DeviceMapping{PathOnHost: parts[0], PathInContainer: parts[0], CgroupPermissions: "rwm"}
	if len(parts) > 1 && parts[1] != "" {
		m.PathInContainer = parts[1]
	}
	if len(parts) > 2 && parts[2] != "" {
		m.CgroupPermissions = parts[2]
	}
	return m
}

func toDeviceRequest(g GPURequest) container.DeviceRequest {
	req := container.DeviceRequest{Driver: "nvidia", Capabilities: [][]string{{"gpu"}}}
	if len(g.DeviceIDs) > 0 {
		req.DeviceIDs = g.DeviceIDs
		return req
	}
	req.Count = g.Count
	if req.Count == 0 {
		req.Count = -1
	}
	return req
}

// RuntimeNames returns the OCI runtimes the Docker daemon has registered,
// used to detect whether the nvidia container runtime is installed.
func (c *Client) RuntimeNames(ctx context.Context) ([]string, error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("docker: info: %w", err)
	}
	names := make([]string, 0, len(info.Runtimes))
	for name := range info.Runtimes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// DockerRootDir returns the daemon's storage root, where named volumes live.
func (c *Client) DockerRootDir(ctx context.Context) (string, error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("docker: info: %w", err)
	}
	return info.DockerRootDir, nil
}

// BridgeGatewayIP returns the gateway IP of Docker's default "bridge"
// network: the address from which a container attached to that network
// (the default whenever Create's NetworkingConfig is nil, which is every
// container this Client creates) can reach the host. Used by
// cmd/levelrail/mesh.go's containerDNSAddr to compute a
// container-reachable address for the mesh DNS server, since no
// WireGuard mesh IP is bound to anything yet.
func (c *Client) BridgeGatewayIP(ctx context.Context) (string, error) {
	inspect, err := c.networkInspect(ctx, "bridge")
	if err != nil {
		return "", fmt.Errorf("docker: inspect bridge network: %w", err)
	}
	return gatewayIPFromNetworkInspect(inspect.IPAM.Config)
}

// gatewayIPFromNetworkInspect picks the first non-empty gateway out of
// cfg, split out of BridgeGatewayIP so it can be table-tested against the
// handful of shapes IPAM.Config can actually take (no entries, one entry
// with a gateway, one entry without, several) without a live daemon.
func gatewayIPFromNetworkInspect(cfg []dockernetwork.IPAMConfig) (string, error) {
	if len(cfg) == 0 {
		return "", fmt.Errorf("docker: bridge network has no IPAM config")
	}
	for _, c := range cfg {
		if c.Gateway.IsValid() {
			return c.Gateway.String(), nil
		}
	}
	return "", fmt.Errorf("docker: bridge network IPAM config has no gateway")
}

func toDockerPorts(ports []PortBinding) (dockernetwork.PortSet, dockernetwork.PortMap, error) {
	if len(ports) == 0 {
		return nil, nil, nil
	}

	exposed := make(dockernetwork.PortSet, len(ports))
	bindings := make(dockernetwork.PortMap, len(ports))

	for _, p := range ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		port, err := dockernetwork.ParsePort(strconv.Itoa(p.ContainerPort) + "/" + proto)
		if err != nil {
			return nil, nil, fmt.Errorf("port %d/%s: %w", p.ContainerPort, proto, err)
		}

		exposed[port] = struct{}{}

		hostPort := ""
		if p.HostPort != 0 {
			hostPort = strconv.Itoa(p.HostPort)
		}
		var hostIP netip.Addr
		if p.HostIP != "" {
			if hostIP, err = netip.ParseAddr(p.HostIP); err != nil {
				return nil, nil, fmt.Errorf("port %d/%s: host address %q: %w", p.ContainerPort, proto, p.HostIP, err)
			}
		}
		bindings[port] = append(bindings[port], dockernetwork.PortBinding{HostIP: hostIP, HostPort: hostPort})
	}

	return exposed, bindings, nil
}

func toDockerMounts(volumes []VolumeMount) []mount.Mount {
	if len(volumes) == 0 {
		return nil
	}
	out := make([]mount.Mount, 0, len(volumes))
	for _, v := range volumes {
		m := mount.Mount{
			Type:     mount.TypeVolume,
			Source:   v.Name,
			Target:   v.ContainerPath,
			ReadOnly: v.ReadOnly,
		}
		if v.NoCopy {
			m.VolumeOptions = &mount.VolumeOptions{NoCopy: true}
		}
		out = append(out, m)
	}
	return out
}

func toDockerBindMounts(mounts []BindMount) []mount.Mount {
	if len(mounts) == 0 {
		return nil
	}
	out := make([]mount.Mount, 0, len(mounts))
	for _, m := range mounts {
		out = append(out, mount.Mount{
			Type:     mount.TypeBind,
			Source:   m.HostPath,
			Target:   m.ContainerPath,
			ReadOnly: m.ReadOnly,
		})
	}
	return out
}

func toDockerEnv(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out) // deterministic order, mainly so tests aren't flaky
	return out
}

// Start implements Runtime.
func (c *Client) Start(ctx context.Context, id string) error {
	if err := c.guardExternalRun(ctx, id); err != nil {
		return err
	}
	if _, err := c.cli.ContainerStart(ctx, id, dockerclient.ContainerStartOptions{}); err != nil {
		if dir := c.secretDirOf(ctx, id); dir != "" {
			if _, serr := os.Stat(dir); errors.Is(serr, os.ErrNotExist) {
				return fmt.Errorf("docker: start container %s: %w", id, ErrSecretFilesMissing)
			}
		}
		return fmt.Errorf("docker: start container %s: %w", id, err)
	}
	return nil
}

// Stop implements Runtime.
func (c *Client) Stop(ctx context.Context, id string, timeout time.Duration) error {
	if err := c.guardExternalRun(ctx, id); err != nil {
		return err
	}
	timeout = c.configuredStopTimeout(ctx, id, timeout)
	opts := dockerclient.ContainerStopOptions{}
	if timeout >= 0 {
		seconds := int(timeout.Seconds())
		opts.Timeout = &seconds
	} else {
		negativeOne := -1
		opts.Timeout = &negativeOne // Engine API convention: -1 means wait indefinitely
	}
	if _, err := c.cli.ContainerStop(ctx, id, opts); err != nil {
		return fmt.Errorf("docker: stop container %s: %w", id, err)
	}
	return nil
}

// Remove implements Runtime.
func (c *Client) Remove(ctx context.Context, id string, force bool) error {
	return c.remove(ctx, id, force, false)
}

// RemoveWithVolumes implements AnonVolumeRemover. Like docker rm -v it deletes
// only the container's anonymous volumes; named volumes always survive.
func (c *Client) RemoveWithVolumes(ctx context.Context, id string, force bool) error {
	return c.remove(ctx, id, force, true)
}

func (c *Client) remove(ctx context.Context, id string, force, volumes bool) error {
	if err := c.guardExternal(ctx, id); err != nil {
		return err
	}
	secretDir := c.secretDirOf(ctx, id)
	if force && c.isPodman(ctx) {
		err := c.removePodman(ctx, id)
		if err == nil {
			dropSecretDir(secretDir)
		}
		return err
	}
	if _, err := c.cli.ContainerRemove(ctx, id, dockerclient.ContainerRemoveOptions{Force: force, RemoveVolumes: volumes}); err != nil {
		if strings.Contains(err.Error(), "already in progress") && c.waitContainerGone(ctx, id) {
			dropSecretDir(secretDir)
			return nil
		}
		return fmt.Errorf("docker: remove container %s: %w", id, err)
	}
	dropSecretDir(secretDir)
	return nil
}

// waitContainerGone covers a concurrent remover: Docker rejects the second
// remove, but the container is going away, so wait for that instead of failing.
func (c *Client) waitContainerGone(ctx context.Context, id string) bool {
	deadline := time.Now().Add(removeInProgressWait)
	for time.Now().Before(deadline) {
		if _, err := c.containerInspect(ctx, id); cerrdefs.IsNotFound(err) {
			return true
		} else if err != nil && ctx.Err() != nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}

const removeInProgressWait = 30 * time.Second

// UpdateResources implements Runtime, via the Engine API's own
// ContainerUpdate call. This adjusts the container's cgroup limits in
// place; it never touches image, env, ports, mounts, or any other part
// of the container's configuration.
func (c *Client) UpdateResources(ctx context.Context, id string, resources Resources) error {
	if err := c.guardExternal(ctx, id); err != nil {
		return err
	}
	update := container.Resources{
		Memory:     resources.MemoryBytes,
		NanoCPUs:   resources.NanoCPUs,
		MemorySwap: updateMemorySwap(resources.MemoryBytes, resources.SwapMemoryBytes),
		CpusetCpus: resources.CPUSetCPUs,
	}
	if update.NanoCPUs == 0 && c.CPULimitSupport(ctx) == CPULimitWeight {
		// Shares of 0 mean unchanged, so a removed limit must restore the default weight.
		update.CPUShares = sharesPerCPU
	}
	c.weightCPULimit(ctx, id, &update)
	if _, err := c.cli.ContainerUpdate(ctx, id, dockerclient.ContainerUpdateOptions{Resources: &update}); err != nil {
		return fmt.Errorf("docker: update resources for container %s: %w", id, err)
	}
	return nil
}

// SyncRestartPolicy implements RestartPolicySyncer. ContainerUpdate changes
// the policy in place, so a container created before the default stays up.
func (c *Client) SyncRestartPolicy(ctx context.Context, id, want string) (bool, error) {
	resp, err := c.containerInspect(ctx, id)
	if err != nil {
		return false, fmt.Errorf("docker: inspect container %s for restart policy: %w", id, err)
	}
	if resp.HostConfig != nil && string(resp.HostConfig.RestartPolicy.Name) == want {
		return false, nil
	}
	if err := c.guardExternal(ctx, id); err != nil {
		return false, err
	}
	update := dockerclient.ContainerUpdateOptions{RestartPolicy: &container.RestartPolicy{Name: container.RestartPolicyMode(want)}}
	if _, err := c.cli.ContainerUpdate(ctx, id, update); err != nil {
		return false, fmt.Errorf("docker: update restart policy for container %s: %w", id, err)
	}
	return true, nil
}

// updateMemorySwap resolves the MemorySwap value UpdateResources sends to
// ContainerUpdate. ContainerCreate treats an omitted MemorySwap as
// "default to 2x memory", but ContainerUpdate does not: it compares the
// new memory limit against whatever MemorySwap is already active on the
// container and rejects the call once memory exceeds it, which made
// every live memory update fail on a container with no pre-existing swap
// limit. Mirror ContainerCreate's own default here so a live update
// converges to the same limits a recreate would produce.
func updateMemorySwap(memoryBytes, swapMemoryBytes int64) int64 {
	if memoryBytes > 0 && swapMemoryBytes == 0 {
		return memoryBytes * 2
	}
	return swapMemoryBytes
}

// EnsureVolume implements Runtime. Docker's VolumeCreate is itself
// idempotent by name (creating a volume that already exists returns the
// existing volume, not an error), so this is a thin wrapper, not a
// check-then-create with its own race window.
func (c *Client) EnsureVolume(ctx context.Context, name string) error {
	return c.EnsureOwnedVolume(ctx, name, VolumeOwner{})
}

// execStderrCap bounds how much of a failed exec's stderr Exec captures
// for the error message it builds. Real diagnostic text from the
// commands this method is meant for (a bad flag, a rejected connection,
// an auth failure) is a handful of lines at most; anything beyond this
// cap almost certainly means the command isn't behaving the way Exec's
// contract assumes (stdout carries the real payload, stderr is
// informational only), so capping bounds memory instead of trusting
// every command to stay well-behaved.
const execStderrCap = 64 * 1024

// cappedBuffer is a bytes.Buffer that silently drops bytes past limit
// instead of growing without bound. Used only for the stderr side of
// Exec's output: losing the tail of an overlong error message is
// acceptable, the alternative (an unbounded buffer fed by a command this
// package doesn't control) is not.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	remaining := c.limit - c.buf.Len()
	if remaining <= 0 {
		return len(p), nil // over the cap: report a full write so stdcopy doesn't treat this as a failure, just drop the bytes
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	c.buf.Write(p)
	return len(p), nil
}

// Exec implements Runtime. It creates an exec configuration on
// containerID, attaches to it to actually run cmd, and returns a
// ReadCloser streaming cmd's stdout back to the caller.
//
// Docker's exec attach stream, with no tty (never requested here), is
// always multiplexed per pkg/stdcopy's frame format even though this
// call only asks for one logical output: stdout is copied straight
// through to the pipe this method returns, stderr is captured
// separately into a capped buffer purely so a non-zero exit has
// something useful to explain itself with. ExecAttach itself has no
// notion of exit status, only ExecInspect does, so exit
// code is checked only after the stream ends, in the background
// goroutine that drives the copy.
func (c *Client) Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error) {
	execID, attached, err := c.execCreateAttach(ctx, containerID, cmd, false)
	if err != nil {
		return nil, err
	}

	pr, pw := io.Pipe()
	// Output only, so cutting the stream when ctx ends loses nothing; ExecWithInput keeps running to protect restores.
	stop := context.AfterFunc(ctx, func() { _ = attached.Conn.Close() })
	go func() {
		defer stop()
		c.streamExecOutput(ctx, containerID, execID, cmd, attached, pw)
	}()
	return pr, nil
}

// ExecWithInput implements Runtime. It is execCreateAttach plus a stdin
// side: everything Exec does (see Exec's own doc comment for the
// stdout/stderr/exit-code handling, unchanged here, both methods share
// streamExecOutput) plus a second goroutine that copies stdin into the
// exec session's write side and then closes it, the same "close the
// write half once the reader is exhausted" signal a real pipe or
// terminal gives a process reading until EOF.
//
// The stdin-copy goroutine and streamExecOutput's own stdout-copy
// goroutine run concurrently, not sequentially: a command that starts
// producing output before this process has finished writing every byte
// of stdin (true of psql on a large dump, which echoes NOTICE/COPY
// progress lines as it goes) would otherwise deadlock, stdin blocked on
// a full kernel pipe buffer nobody is draining because this method
// hadn't gotten to the read side yet.
func (c *Client) ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	execID, attached, err := c.execCreateAttach(ctx, containerID, cmd, true)
	if err != nil {
		return nil, err
	}

	go func() {
		_, copyErr := io.Copy(attached.Conn, stdin)
		// CloseWrite, not Close: the read side (stdout/stderr, drained by
		// streamExecOutput below) is still in use after this goroutine is
		// done with the write side, and attached itself is only closed
		// once, by streamExecOutput's own deferred attached.Close(). A
		// stdin-side copy failure has nowhere to go but here: the caller
		// finds out about it indirectly, through the exec'd command's own
		// reaction to a truncated stdin (a non-zero exit, surfaced by
		// streamExecOutput the same way every other exec failure already
		// is), not through a second, separate error path this method
		// would otherwise need to invent.
		_ = copyErr
		_ = attached.CloseWrite()
	}()

	pr, pw := io.Pipe()
	go c.streamExecOutput(ctx, containerID, execID, cmd, attached, pw)
	return pr, nil
}

// execCreateAttach is Exec and ExecWithInput's shared setup: create an
// exec configuration on containerID for cmd, then attach to it. Factored
// out so the two methods' only real difference, whether AttachStdin is
// set, is a single boolean parameter rather than two near-identical
// copies of ExecCreate/ExecAttach drifting apart over
// time.
func (c *Client) execCreateAttach(ctx context.Context, containerID string, cmd []string, attachStdin bool) (execID string, attached dockerclient.HijackedResponse, err error) {
	created, err := c.cli.ExecCreate(ctx, containerID, dockerclient.ExecCreateOptions{
		Cmd:          cmd,
		AttachStdin:  attachStdin,
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return "", dockerclient.HijackedResponse{}, fmt.Errorf("docker: exec create %v in %s: %w", cmd, containerID, err)
	}

	res, err := c.cli.ExecAttach(ctx, created.ID, dockerclient.ExecAttachOptions{})
	if err != nil {
		return "", dockerclient.HijackedResponse{}, fmt.Errorf("docker: exec attach %v in %s: %w", cmd, containerID, err)
	}
	return created.ID, res.HijackedResponse, nil
}

// ExecExitError is the trailing error Exec's and ExecWithInput's
// returned io.ReadCloser produce, once their stream ends, when cmd
// exited non-zero inside the container: see Runtime.Exec's own doc
// comment for why an exit code is folded into the error a later Read
// returns rather than carried as a second out-of-band field. Every
// caller before this type existed (internal/backup's Dumper and
// Restorer) only ever needed "err != nil means the dump/restore
// failed," so ExitCode and Stderr lived only inside the error's
// formatted message, unrecoverable except by parsing text. This type
// keeps that exact message (Error() reproduces streamExecOutput's
// original format string byte for byte, so nothing that already checks
// err != nil or matches on message substrings, e.g. client_live_test.go's
// "exited 7" check, changes behavior) while making ExitCode and Stderr
// recoverable via errors.As, for a caller like internal/api's exec
// endpoint that has to report a real exit code and stderr back to an
// HTTP client instead of only "the command failed."
type ExecExitError struct {
	Cmd       []string
	Container string
	ExitCode  int
	Stderr    string
}

func (e *ExecExitError) Error() string {
	return fmt.Sprintf("docker: exec %v in %s: exited %d: %s", e.Cmd, e.Container, e.ExitCode, e.Stderr)
}

// streamExecOutput drives the copy from attached's multiplexed stream
// into pw (stdout) and a capped stderr buffer, then resolves pw's
// eventual EOF or error based on the exec's real exit code, not merely
// whether the copy itself errored: a command that writes nothing and
// exits 1 (a missing binary, a rejected connection before any output)
// would otherwise look identical to one that succeeded with an empty
// dump, and that distinction is exactly what a backup caller needs to
// tell "empty database" apart from "the dump silently failed."
func (c *Client) streamExecOutput(ctx context.Context, containerID, execID string, cmd []string, attached dockerclient.HijackedResponse, pw *io.PipeWriter) {
	defer attached.Close()

	stderr := &cappedBuffer{limit: execStderrCap}
	if _, err := stdcopy.StdCopy(pw, stderr, attached.Reader); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		_ = pw.CloseWithError(fmt.Errorf("docker: exec %v in %s: read output: %w", cmd, containerID, err))
		return
	}

	exitCode, err := waitExecExit(ctx, execExitPoll, func(ctx context.Context) (bool, int, error) {
		inspect, err := c.cli.ExecInspect(ctx, execID, dockerclient.ExecInspectOptions{})
		return inspect.Running, inspect.ExitCode, err
	})
	if err != nil {
		_ = pw.CloseWithError(fmt.Errorf("docker: exec %v in %s: inspect after completion: %w", cmd, containerID, err))
		return
	}
	if exitCode != 0 {
		_ = pw.CloseWithError(&ExecExitError{
			Cmd:       cmd,
			Container: containerID,
			ExitCode:  exitCode,
			Stderr:    strings.TrimSpace(stderr.buf.String()),
		})
		return
	}
	_ = pw.Close()
}

// ensureImage pulls ref if it isn't already present locally. Reconcile
// calls happen often (event-driven plus periodic resync); pulling
// unconditionally on every call would be slow and noisy, so this checks
// first and only pulls on a genuine local miss. auth is nil for an
// unauthenticated (public) pull. forcePull (ContainerSpec.ForcePull)
// skips the local-presence check entirely: the only way a mutable tag
// like ":latest" gets re-pulled when it hasn't changed on Docker's own
// terms.
//
// onPull, when set, receives the pull's progress; a local hit reports a single
// Done event with Status "cached".
func (c *Client) ensureImage(ctx context.Context, ref string, auth *RegistryAuth, forcePull bool, onPull func(PullEvent)) error {
	return c.ensureImagePlatform(ctx, ref, auth, forcePull, onPull, "")
}

// ensureImagePlatform is ensureImage for an image pinned to platform ("" keeps the node default).
func (c *Client) ensureImagePlatform(ctx context.Context, ref string, auth *RegistryAuth, forcePull bool, onPull func(PullEvent), platform string) error {
	if !forcePull {
		inspect, err := c.inspectImage(ctx, ref)
		if err == nil && platform != "" && !platformMatches(platform, inspect.Os, inspect.Architecture, inspect.Variant) {
			err = cerrdefs.ErrNotFound.WithMessage("local image is not " + platform)
		}
		if err == nil {
			if onPull != nil {
				onPull(PullEvent{Phase: PullPhaseDone, Ref: ref, Status: PullStatusCached, Percent: 100})
			}
			return nil
		}
		if !cerrdefs.IsNotFound(err) {
			return fmt.Errorf("docker: inspect image %q: %w", ref, err)
		}
	}

	return pulls.do(ctx, pullKey(ref, auth)+"\x00"+platform, func() error {
		return c.pullImage(ctx, ref, auth, onPull, platform)
	})
}

// pulls dedupes and caps image pulls across all deploy pipelines.
var pulls = newPullGroup()

func (c *Client) pullImage(ctx context.Context, ref string, auth *RegistryAuth, onPull func(PullEvent), platform string) error {
	pullOpts := dockerclient.ImagePullOptions{Platforms: PullPlatforms(platform)}
	from, mirrored := mirrorFrom(ctx, ref, auth)
	if mirrored {
		auth = mirrorAuth(ctx, from)
	}
	if auth != nil {
		encoded, err := authconfig.Encode(auth.authConfig())
		if err != nil {
			return fmt.Errorf("docker: encode registry auth for image %q: %w", ref, err)
		}
		pullOpts.RegistryAuth = encoded
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if capped := capPullEvents(onPull, cancel); capped != nil {
		onPull = capped
	}
	rc, err := c.cli.ImagePull(ctx, from, pullOpts)
	if err != nil {
		return fmt.Errorf("docker: pull image %q: %w%s", from, err, pullAuthHint(from, auth, err))
	}
	defer func() {
		_ = rc.Close() // read side, fully drained by io.Copy below; nothing actionable on a close error here
	}()
	if onPull == nil {
		if _, err := io.Copy(io.Discard, rc); err != nil {
			return fmt.Errorf("docker: pull image %q: reading progress stream: %w", ref, err)
		}
		return c.tagMirrored(ctx, from, ref)
	}
	if err := NewPullTracker(ref, PullConfigFromEnv(os.LookupEnv), onPull).Consume(rc); err != nil {
		if errors.Is(context.Cause(ctx), ErrPullTooLarge) {
			return fmt.Errorf("docker: pull image %q stopped: %w (raise images.max_pull_mb to allow it)", ref, ErrPullTooLarge)
		}
		return fmt.Errorf("docker: pull image %q: %w%s", from, err, pullAuthHint(from, auth, err))
	}
	return c.tagMirrored(ctx, from, ref)
}

// tagMirrored names a mirrored pull as ref. The engine cannot tag a digest, so
// a pinned pull stays under the mirror name and runRef finds it there.
func (c *Client) tagMirrored(ctx context.Context, from, ref string) error {
	if from == ref || strings.Contains(ref, "@") {
		return nil
	}
	if _, err := c.cli.ImageTag(ctx, dockerclient.ImageTagOptions{Source: from, Target: ref}); err != nil {
		return fmt.Errorf("docker: tag mirrored image %q as %q: %w", from, ref, err)
	}
	return nil
}

// pullAuthHint says whether a credential was sent when a registry refuses a pull, so the operator knows where to look.
func pullAuthHint(ref string, auth *RegistryAuth, err error) string {
	msg := strings.ToLower(err.Error())
	// A daemon that was never reached also says "permission denied", and no registry saw the request.
	if dockerclient.IsErrConnectionFailed(err) || strings.Contains(msg, "permission denied while trying to connect") {
		return ""
	}
	if !strings.Contains(msg, "unauthorized") && !strings.Contains(msg, "denied") && !strings.Contains(msg, "authentication required") {
		return ""
	}
	host := RegistryHost(ref)
	if auth == nil {
		return fmt.Sprintf(" (no registry credential was sent: attach one to the app, or save one for %s and make sure the setting registry.match_credentials_by_host is on)", host)
	}
	return fmt.Sprintf(" (a registry credential was sent to %s and refused: check that it is valid and can read this image)", host)
}

// ListImages implements Runtime.
func (c *Client) ListImages(ctx context.Context, repo string) ([]ImageInfo, error) {
	f := make(dockerclient.Filters)
	f.Add("reference", repo)

	summaries, err := c.cli.ImageList(ctx, dockerclient.ImageListOptions{Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list images for %q: %w", repo, err)
	}

	var out []ImageInfo
	for _, s := range summaries.Items {
		createdAt := time.Unix(s.Created, 0).UTC()
		for _, tag := range s.RepoTags {
			out = append(out, ImageInfo{Tag: tag, CreatedAt: createdAt})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })

	return out, nil
}

// Events implements Runtime.
func (c *Client) Events(ctx context.Context) (<-chan Event, <-chan error) {
	f := make(dockerclient.Filters)
	f.Add("type", string(events.ContainerEventType))
	// Filtered by the daemon so exec and healthcheck events are never encoded or sent.
	for _, a := range lifecycleActions {
		f.Add("event", a)
	}

	stream := c.cli.Events(ctx, dockerclient.EventsListOptions{Filters: f})
	rawEvents, rawErrs := stream.Messages, stream.Err

	out := make(chan Event)
	outErr := make(chan error, 1)

	go func() {
		defer close(out)
		defer close(outErr)
		for {
			select {
			case <-ctx.Done():
				return
			case err, ok := <-rawErrs:
				if !ok {
					return
				}
				if err != nil {
					outErr <- err
				}
				return
			case msg, ok := <-rawEvents:
				if !ok {
					return
				}
				action := mapAction(msg.Action)
				if action == "" || isHolderEvent(msg.Actor.Attributes) {
					continue // not a lifecycle action a controller needs
				}
				ev := Event{
					Action:        action,
					ContainerName: msg.Actor.Attributes["name"],
					Time:          eventTime(msg),
				}
				if code, err := strconv.Atoi(msg.Actor.Attributes["exitCode"]); err == nil && action == EventDie {
					ev.ExitCode, ev.HasExitCode = code, true
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return out, outErr
}

// eventTime extracts msg's timestamp, preferring TimeNano (full
// nanosecond-precision Unix time, not a fractional remainder of Time)
// when the daemon sets it, falling back to the whole-second Time field
// for older daemons or event sources that only populate that one.
// Without this, every Event's Time field silently stayed the zero
// value: nothing broke loudly (Action/ContainerName, the only fields
// every other consumer of Events reads, were always populated
// correctly), but any consumer keyed on Time, like
// internal/alerting.RestartTracker's restart-window counting, would
// silently never count anything against a real time window.
func eventTime(msg events.Message) time.Time {
	if msg.TimeNano != 0 {
		return time.Unix(0, msg.TimeNano)
	}
	if msg.Time != 0 {
		return time.Unix(msg.Time, 0)
	}
	return time.Time{}
}

// lifecycleActions are the daemon actions mapAction understands.
var lifecycleActions = []string{"start", "die", "stop", "oom", "kill"}

func mapAction(a events.Action) EventAction {
	switch string(a) {
	case "start":
		return EventStart
	case "die":
		return EventDie
	case "stop":
		return EventStop
	case "kill":
		return EventKill
	case "oom":
		return EventOOM
	default:
		return ""
	}
}

// healthFromStatus reads the healthcheck state out of a container list Status text such as "Up 2 minutes (healthy)".
func healthFromStatus(status string) string {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(health: starting)"):
		return "starting"
	}
	return ""
}
