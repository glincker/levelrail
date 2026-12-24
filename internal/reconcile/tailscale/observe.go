package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

const (
	graceEnv         = "APP_TAILSCALE_CONNECT_GRACE"
	checkTimeoutEnv  = "APP_TAILSCALE_CHECK_TIMEOUT"
	recheckEnv       = "APP_TAILSCALE_RECHECK"
	crashEnv         = "APP_TAILSCALE_CRASH_RESTARTS"
	logLinesEnv      = "APP_TAILSCALE_LOG_LINES"
	probeIntervalEnv = "APP_TAILSCALE_PROBE_INTERVAL"
	probeRetryEnv    = "APP_TAILSCALE_PROBE_RETRY"
	probeDialEnv     = "APP_TAILSCALE_PROBE_DIAL_SECONDS"

	defaultGrace        = time.Minute
	defaultCheckTimeout = 10 * time.Second
	defaultRecheck      = 5 * time.Second
	defaultCrashLimit   = 3
	// One failed attempt logs about 200 lines.
	defaultLogLines      = 1000
	defaultProbeInterval = 5 * time.Minute
	defaultProbeRetry    = time.Minute
	defaultProbeDial     = 3

	maxExecOutput = 1 << 20
	// What Tailscale answers when it refuses the key itself, or the tags asked for with it.
	badKeyMarker  = "invalid key"
	badTagsMarker = "requested tags"
)

// probeScript tells a silent drop from a refused port: only a drop is a firewall.
const probeScript = `if out=$(nc -z -v -w "$0" "$1" "$2" 2>&1); then echo open; else case "$out" in *"timed out"*|*unreachable*) echo blocked;; *) echo closed;; esac; fi`

type logTailer interface {
	TailLogs(ctx context.Context, name string, lines int) (string, error)
}

type probeVerdict struct {
	key     string
	blocked bool
	at      time.Time
}

// probes outlives the controller, which is rebuilt every pass.
var probes sync.Map

func (c *Controller) exec(ctx context.Context, id string, stdin io.Reader, cmd ...string) ([]byte, error) {
	// ref: 1806ec07db5b
	return runExec(ctx, c.runtime, id, stdin, cmd)
}

func runExec(ctx context.Context, rt docker.Runtime, id string, stdin io.Reader, cmd []string) ([]byte, error) {
	limit := envDuration(checkTimeoutEnv, defaultCheckTimeout)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out io.ReadCloser
	var err error
	if stdin != nil {
		// Closing our side does not end the process, so it also gets its own deadline.
		cmd = append([]string{"timeout", "-k", "1", strconv.Itoa(max(1, int(limit.Seconds())))}, cmd...)
		out, err = rt.ExecWithInput(ctx, id, cmd, stdin)
	} else {
		out, err = rt.Exec(ctx, id, cmd)
	}
	if err != nil {
		return nil, fmt.Errorf("exec: %w", err)
	}
	defer func() { _ = out.Close() }()
	// Runtimes only bind the start of an exec to ctx, and a hung command would block this read forever.
	stop := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer stop()
	raw, err := io.ReadAll(io.LimitReader(out, maxExecOutput))
	if ctx.Err() != nil {
		return raw, fmt.Errorf("exec: %w", ctx.Err())
	}
	if err != nil {
		return raw, fmt.Errorf("exec: %w", err)
	}
	return raw, nil
}

func nodeStatus(ctx context.Context, rt docker.Runtime, id string) (tailnet.Status, error) {
	raw, err := runExec(ctx, rt, id, nil, []string{"tailscale", "status", "--json", "--peers=false"})
	if err != nil {
		return tailnet.Status{}, err
	}
	return tailnet.ParseStatus(bytes.NewReader(raw))
}

// ReadStatus asks this control plane's node for its live status; found is false without one running.
func ReadStatus(ctx context.Context, rt docker.Runtime, prefix string) (st tailnet.Status, found bool, err error) {
	state, err := rt.InspectByName(ctx, ContainerName(prefix))
	if err != nil {
		return st, false, fmt.Errorf("tailscale: inspect: %w", err)
	}
	if state == nil || !state.Running || !ownedBy(state, "") {
		return st, false, nil
	}
	st, err = nodeStatus(ctx, rt, state.ID)
	return st, err == nil, err
}

func (c *Controller) observe(ctx context.Context, state *docker.ContainerState, deployed bool) (reconcile.Result, error) {
	var st tailnet.Status
	if state.Running {
		// An unreadable status is "not connected yet", judged by the grace period below.
		st, _ = nodeStatus(ctx, c.runtime, state.ID)
	}
	if !st.Running() {
		return c.notConnected(ctx, state, st, deployed), nil
	}
	return c.publish(ctx, state, st)
}

func (c *Controller) notConnected(ctx context.Context, state *docker.ContainerState, st tailnet.Status, deployed bool) reconcile.Result {
	if st.State == tailnet.StateNeedsMachineAuth {
		return ready(reconcile.ConditionFalse, ReasonNeedsApproval, "this device waits for approval; approve it on the Machines page of the Tailscale admin console")
	}
	var exit *docker.ExitState
	if insp, ok := c.runtime.(docker.ExitStateInspector); ok {
		if es, err := insp.InspectExitState(ctx, state.Name); err == nil {
			exit = es
		}
	}
	// A pass that just replaced the container has a fresh log, so an old refusal cannot count.
	if !deployed {
		switch log := c.recentLog(ctx, state.Name); {
		case strings.Contains(log, badTagsMarker):
			return ready(reconcile.ConditionFalse, ReasonBadTags, "Tailscale refused the tags; the key's owner must be allowed to use them in the tailnet policy file")
		case strings.Contains(log, badKeyMarker):
			return ready(reconcile.ConditionFalse, ReasonBadKey, "Tailscale refused the auth key; it may be used, expired or revoked. Create a new key and save it")
		}
	}
	young := deployed
	if exit != nil && !exit.StartedAt.IsZero() {
		young = c.now().Sub(exit.StartedAt) < envDuration(graceEnv, defaultGrace)
	}
	if exit != nil && exit.RestartCount >= envInt(crashEnv, defaultCrashLimit) && (!state.Running || young) {
		return ready(reconcile.ConditionFalse, "CrashLooping", fmt.Sprintf("the Tailscale container keeps exiting (%d restarts, last exit code %d); check its logs", exit.RestartCount, exit.ExitCode))
	}
	if !state.Running {
		return ready(reconcile.ConditionFalse, "NotRunning", "the Tailscale container is not running; check its logs")
	}
	if young {
		res := ready(reconcile.ConditionUnknown, ReasonConnecting, "Tailscale is starting and is not connected yet")
		res.RequeueAfter, res.KeyOnly = envDuration(recheckEnv, defaultRecheck), true
		return res
	}
	if st.State == tailnet.StateNeedsLogin {
		return ready(reconcile.ConditionFalse, ReasonNeedsLogin, "this device is logged out or its key expired; create a new auth key and save it")
	}
	return ready(reconcile.ConditionFalse, "NotConnected", "Tailscale is running but not connected; check outbound HTTPS access from this server")
}

// recentLog is only searched for known answers; its text never reaches the status.
func (c *Controller) recentLog(ctx context.Context, name string) string {
	tailer, ok := c.runtime.(logTailer)
	if !ok {
		return ""
	}
	tail, err := tailer.TailLogs(ctx, name, envInt(logLinesEnv, defaultLogLines))
	if err != nil {
		return ""
	}
	return tail
}

// publish makes the node serve exactly the stored targets, then reports what stands in the way.
func (c *Controller) publish(ctx context.Context, state *docker.ContainerState, st tailnet.Status) (reconcile.Result, error) {
	rows, err := c.store.ListTailscaleServes(ctx)
	if err != nil {
		return failed("StoreError", err)
	}
	var serves []tailnet.Serve
	var unreachable []string
	networks := map[string]bool{NetworkName(c.prefix): true}
	wantsFunnel, dashboard := false, false
	for _, row := range rows {
		upstream, network := c.dashboardOrigin, ""
		if row.App != "" {
			upstream, network, err = c.appUpstream(ctx, row.App)
			if errors.Is(err, errAppGone) {
				continue
			}
			if err != nil {
				return failed("StoreError", err)
			}
		}
		if network != "" {
			networks[network] = true
			if !onNetwork(state, network) {
				if err := c.runtime.NetworkConnect(ctx, network, state.ID); err != nil {
					upstream = ""
				}
			}
		}
		if upstream == "" {
			unreachable = append(unreachable, targetLabel(row.App))
			continue
		}
		dashboard = dashboard || row.App == ""
		wantsFunnel = wantsFunnel || row.Funnel
		serves = append(serves, tailnet.Serve{Port: row.Port, Upstream: upstream, Funnel: row.Funnel && st.FunnelAllowed})
	}

	// Without a certificate nothing can be served over HTTPS, so nothing is published.
	httpsOff := len(serves) > 0 && (!st.HTTPS || st.DNSName == "")
	if httpsOff {
		serves = nil
	}
	if err := c.applyServes(ctx, state.ID, tailnet.BuildServeConfig(st.DNSName, serves)); err != nil {
		return failed(ReasonServeFailed, err)
	}
	// Left last, so an app network is only dropped once nothing is served from it.
	for _, n := range state.Networks {
		if !networks[n.Name] {
			if err := c.runtime.NetworkDisconnect(ctx, n.Name, state.ID, true); err != nil {
				return failed("NetworkFailed", err)
			}
		}
	}

	switch {
	case httpsOff:
		return ready(reconcile.ConditionFalse, ReasonHTTPSDisabled, "connected, but HTTPS certificates are off for this tailnet; turn on MagicDNS and HTTPS Certificates on the DNS page of the Tailscale admin console"), nil
	case wantsFunnel && !st.FunnelAllowed:
		return ready(reconcile.ConditionFalse, ReasonFunnelNotAllowed, "connected, but this tailnet does not let this device use Funnel, so the address stays private; add the funnel node attribute in the Tailscale policy file"), nil
	case len(unreachable) > 0:
		return ready(reconcile.ConditionFalse, ReasonAppUnreachable, "connected, but these cannot be reached from the Tailscale container: "+strings.Join(unreachable, ", ")), nil
	case dashboard:
		if notice := c.dashboardBlocked(ctx, state); notice != "" {
			return ready(reconcile.ConditionFalse, ReasonOriginBlocked, notice), nil
		}
	}
	return ready(reconcile.ConditionTrue, "Connected", ""), nil
}

// errAppGone means the served app was deleted and its row with it.
var errAppGone = errors.New("app is gone")

func targetLabel(app string) string {
	if app == "" {
		return "the dashboard"
	}
	return app
}

// appUpstream resolves an app by its own network, since two apps may share a
// short service name. A deleted app loses its row, so a later app of the same
// name is never published by accident.
func (c *Controller) appUpstream(ctx context.Context, app string) (upstream, network string, err error) {
	svc, err := c.store.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		if err := c.store.DeleteTailscaleServe(ctx, app); err != nil {
			return "", "", fmt.Errorf("forget deleted app: %w", err)
		}
		return "", "", errAppGone
	}
	if err != nil {
		return "", "", fmt.Errorf("read app: %w", err)
	}
	if c.appTarget == nil || svc.NodeID != "" || svc.Port <= 0 {
		return "", "", nil
	}
	t := c.appTarget(svc)
	if t.Network == "" || t.Alias == "" {
		return "", "", nil
	}
	return "http://" + t.Alias + "." + t.Network + ":" + strconv.Itoa(svc.Port), t.Network, nil
}

func (c *Controller) applyServes(ctx context.Context, id string, want tailnet.ServeConfig) error {
	raw, err := c.exec(ctx, id, nil, "tailscale", "serve", "status", "--json")
	if err != nil {
		return fmt.Errorf("read serve config: %w", err)
	}
	var current tailnet.ServeConfig
	if err := json.Unmarshal(raw, &current); err != nil {
		return fmt.Errorf("parse serve config: %w", err)
	}
	if current.Same(want) {
		return nil
	}
	body, err := json.Marshal(want)
	if err != nil {
		return fmt.Errorf("encode serve config: %w", err)
	}
	if _, err := c.exec(ctx, id, bytes.NewReader(body), "tailscale", "serve", "set-raw"); err != nil {
		return fmt.Errorf("write serve config: %w", err)
	}
	return nil
}

// dashboardBlocked reports a host firewall that drops the container's traffic.
// It names the rule to add and never changes the firewall.
func (c *Controller) dashboardBlocked(ctx context.Context, state *docker.ContainerState) string {
	u, err := url.Parse(c.dashboardOrigin)
	if err != nil {
		return ""
	}
	var last probeVerdict
	if v, ok := probes.Load(state.Name); ok {
		last, _ = v.(probeVerdict)
	}
	key := state.ID + " " + u.Host
	wait := envDuration(probeIntervalEnv, defaultProbeInterval)
	if last.blocked {
		wait = envDuration(probeRetryEnv, defaultProbeRetry)
	}
	if last.key != key || c.now().Sub(last.at) >= wait {
		out, err := c.exec(ctx, state.ID, nil, "sh", "-c", probeScript, strconv.Itoa(envInt(probeDialEnv, defaultProbeDial)), u.Hostname(), u.Port())
		if err != nil {
			// No verdict, so none is invented.
			return ""
		}
		last = probeVerdict{key: key, blocked: strings.TrimSpace(string(out)) == "blocked", at: c.now()}
		probes.Store(state.Name, last)
	}
	if !last.blocked {
		return ""
	}
	msg := fmt.Sprintf("connected, but a firewall on this host blocks the Tailscale container from the dashboard on port %s", u.Port())
	if subnet := c.subnet(ctx); subnet != "" {
		msg += fmt.Sprintf("\nsudo ufw allow from %s to any port %s proto tcp", subnet, u.Port())
	}
	return msg
}

func (c *Controller) subnet(ctx context.Context) string {
	admin, ok := c.runtime.(docker.NetworkAdmin)
	if !ok {
		return ""
	}
	name := NetworkName(c.prefix)
	list, err := admin.DescribeNetworks(ctx, name)
	if err != nil {
		return ""
	}
	for _, n := range list {
		if n.Name == name && len(n.Subnets) > 0 {
			return n.Subnets[0]
		}
	}
	return ""
}
