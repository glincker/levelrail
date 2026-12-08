package cloudflaretunnel

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
)

const (
	probeImageEnv    = "APP_CLOUDFLARED_PROBE_IMAGE"
	probeIntervalEnv = "APP_CLOUDFLARED_PROBE_INTERVAL"
	probeRetryEnv    = "APP_CLOUDFLARED_PROBE_RETRY"
	probeTimeoutEnv  = "APP_CLOUDFLARED_PROBE_TIMEOUT"
	probeDialEnv     = "APP_CLOUDFLARED_PROBE_DIAL_SECONDS"
)

const (
	defaultProbeImage    = "alpine:3.20"
	defaultProbeInterval = 5 * time.Minute
	defaultProbeRetry    = time.Minute
	defaultProbeTimeout  = time.Minute
	defaultProbeDial     = 3

	probeRoleValue = ControllerName + "-probe"
	originHost     = "host.docker.internal"
	// A probe container left behind by a crash exits on its own.
	probeTTLSeconds = "120"
)

// ReasonOriginBlocked marks a connected tunnel whose connector cannot reach this host.
const ReasonOriginBlocked = "OriginBlocked"

// FirewallCommandPrefix starts every command line in the blocked origin message.
const FirewallCommandPrefix = "sudo ufw allow from "

// Silent drops end in a timeout; a refused port is reachable but has no listener.
const probeScript = `for p; do if out=$(nc -z -v -w "$0" ` + originHost + ` "$p" 2>&1); then echo "$p open"; ` +
	`else case "$out" in *"timed out"*|*unreachable*) echo "$p blocked";; *) echo "$p closed";; esac; fi; done`

const configLogMarker = "Updated to new configuration"

var originServicePattern = regexp.MustCompile(`([a-z]+)://host\.docker\.internal(?::(\d{1,5}))?`)

type originState struct {
	// routed are the host ports the tunnel's own routes name, kept after the log line scrolls away.
	routedFor string
	routed    []int

	key     string
	blocked []int
	at      time.Time
}

// originStates outlives the controller, which is rebuilt every pass.
var originStates sync.Map

// WithOriginPorts sets the host ports checked when the connector log names no route to this host.
func WithOriginPorts(ports ...int) Option {
	// ref: fb5991c89f56
	return func(c *Controller) { c.originPorts = ports }
}

// checkOrigin downgrades a connected result when a host firewall drops the connector's traffic.
// It only reports the commands and never changes the firewall.
func (c *Controller) checkOrigin(ctx context.Context, state *docker.ContainerState, subnet netip.Prefix, res reconcile.Result) reconcile.Result {
	var st originState
	if v, ok := originStates.Load(state.Name); ok {
		st, _ = v.(originState)
	}
	if st.routedFor != state.ID {
		st.routedFor, st.routed = state.ID, nil
	}
	if routed := c.routedPorts(ctx, state.Name); len(routed) > 0 {
		st.routed = routed
	}
	ports := st.routed
	if len(ports) == 0 {
		ports = c.originPorts
	}
	if len(ports) == 0 {
		return res
	}

	key := fmt.Sprintf("%s %s %v", state.ID, subnet, ports)
	wait := envDuration(probeIntervalEnv, defaultProbeInterval)
	if len(st.blocked) > 0 {
		wait = envDuration(probeRetryEnv, defaultProbeRetry)
	}
	if st.key != key || c.now().Sub(st.at) >= wait {
		blocked, err := c.probeOrigin(ctx, ports)
		switch {
		case err == nil:
			st.blocked = blocked
		case !strings.HasPrefix(st.key, state.ID+" "):
			// No verdict for this container yet, so none is invented.
			st.blocked = nil
		}
		st.key, st.at = key, c.now()
	}
	originStates.Store(state.Name, st)
	if len(st.blocked) == 0 {
		return res
	}
	return unhealthy(ReasonOriginBlocked, blockedMessage(NetworkName(c.prefix), subnet, st.blocked))
}

func blockedMessage(network string, subnet netip.Prefix, ports []int) string {
	list := make([]string, len(ports))
	commands := make([]string, len(ports))
	for i, p := range ports {
		list[i] = strconv.Itoa(p)
		commands[i] = fmt.Sprintf("%s%s to any port %d proto tcp", FirewallCommandPrefix, subnet, p)
	}
	return fmt.Sprintf("connected to Cloudflare, but a firewall on this host blocks the connector network %s (subnet %s) on port %s, so visitors time out; run the command below or the same rule in your firewall",
		network, subnet, strings.Join(list, ", ")) + "\n" + strings.Join(commands, "\n")
}

// routedPorts reads the host ports from the route configuration cloudflared logs.
func (c *Controller) routedPorts(ctx context.Context, name string) []int {
	tailer, ok := c.runtime.(logTailer)
	if !ok {
		return nil
	}
	tail, err := tailer.TailLogs(ctx, name, envInt(logLinesEnv, defaultLogLines))
	if err != nil {
		return nil
	}
	return parseRoutedPorts(tail)
}

func parseRoutedPorts(logs string) []int {
	i := strings.LastIndex(logs, configLogMarker)
	if i < 0 {
		return nil
	}
	line, _, _ := strings.Cut(logs[i:], "\n")
	var ports []int
	for _, m := range originServicePattern.FindAllStringSubmatch(line, -1) {
		port, err := strconv.Atoi(m[2])
		if err != nil {
			port = map[string]int{"http": 80, "https": 443}[m[1]]
		}
		if port > 0 && port <= 65535 && !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	slices.Sort(ports)
	return ports
}

// probeOrigin dials the host from a short lived container on the connector network,
// because the connector image has no shell. It returns the ports that were dropped.
func (c *Controller) probeOrigin(ctx context.Context, ports []int) (blocked []int, err error) {
	ctx, cancel := context.WithTimeout(ctx, envDuration(probeTimeoutEnv, defaultProbeTimeout))
	defer cancel()

	name := ContainerName(c.prefix) + "-probe"
	old, err := c.runtime.InspectByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("inspect %q: %w", name, err)
	}
	if old != nil {
		if old.Labels[roleLabelKey] != probeRoleValue {
			return nil, fmt.Errorf("a container named %q is not ours", name)
		}
		if err := c.runtime.Remove(ctx, old.ID, true); err != nil {
			return nil, fmt.Errorf("remove old %q: %w", name, err)
		}
	}

	image := strings.TrimSpace(os.Getenv(probeImageEnv))
	if image == "" {
		image = defaultProbeImage
	}
	network := NetworkName(c.prefix)
	spec := docker.ContainerSpec{
		Name:            name,
		Image:           image,
		Entrypoint:      []string{"sleep"},
		Command:         []string{probeTTLSeconds},
		NetworkMode:     network,
		Network:         &docker.NetworkAttachment{Name: network},
		ReservedNetwork: true,
		ExtraHosts:      []string{hostGatewayEntry},
		Labels:          map[string]string{roleLabelKey: probeRoleValue},
	}
	if c.instanceID != "" {
		spec.Labels[appspec.InstanceLabelKey] = c.instanceID
	}
	id, err := c.runtime.Create(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("create %q: %w", name, err)
	}
	defer func() {
		rmCtx, rmCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultStopTimeout)
		defer rmCancel()
		if rmErr := c.runtime.Remove(rmCtx, id, true); rmErr != nil && err == nil {
			err = fmt.Errorf("remove %q: %w", name, rmErr)
		}
	}()
	if err := c.runtime.Start(ctx, id); err != nil {
		return nil, fmt.Errorf("start %q: %w", name, err)
	}

	cmd := []string{"sh", "-c", probeScript, strconv.Itoa(envInt(probeDialEnv, defaultProbeDial))}
	for _, p := range ports {
		cmd = append(cmd, strconv.Itoa(p))
	}
	out, err := c.runtime.Exec(ctx, id, cmd)
	if err != nil {
		return nil, fmt.Errorf("probe origin: %w", err)
	}
	defer func() { _ = out.Close() }()
	raw, err := io.ReadAll(io.LimitReader(out, 4<<10))
	if err != nil {
		return nil, fmt.Errorf("read probe: %w", err)
	}
	answered := 0
	for _, p := range ports {
		switch {
		case strings.Contains("\n"+string(raw), fmt.Sprintf("\n%d blocked\n", p)):
			blocked = append(blocked, p)
			answered++
		case strings.Contains("\n"+string(raw), fmt.Sprintf("\n%d ", p)):
			answered++
		}
	}
	if answered != len(ports) {
		return nil, fmt.Errorf("probe origin: incomplete answer")
	}
	return blocked, nil
}
