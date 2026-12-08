package cloudflaretunnel

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

const (
	metricsEnv      = "APP_CLOUDFLARED_METRICS_ADDR"
	connectGraceEnv = "APP_CLOUDFLARED_CONNECT_GRACE"
	checkTimeoutEnv = "APP_CLOUDFLARED_CHECK_TIMEOUT"
	recheckEnv      = "APP_CLOUDFLARED_RECHECK"
	crashEnv        = "APP_CLOUDFLARED_CRASH_RESTARTS"
	logLinesEnv     = "APP_CLOUDFLARED_LOG_LINES"
)

const (
	// Loopback inside the container, so no neighbour can reach the metrics server.
	defaultMetricsAddr  = "127.0.0.1:20241"
	defaultConnectGrace = time.Minute
	defaultCheckTimeout = 5 * time.Second
	defaultRecheck      = 5 * time.Second
	defaultCrashLimit   = 3
	defaultLogLines     = 200
)

// ReasonConnecting marks a container still inside its connect grace period.
const ReasonConnecting = "Connecting"

// badTokenMarkers are cloudflared log lines that mean the token itself is refused.
var badTokenMarkers = []string{
	"provided tunnel token is not valid",
	"invalid tunnel secret",
	"invalid tunnel token",
	// Every refusal the edge sends at registration starts this way.
	"unauthorized:",
}

// rejectedTokens remembers a refusal per container, since the controller is rebuilt
// every pass and the log line scrolls away between restarts.
var rejectedTokens sync.Map

// logTailer is the optional runtime capability for reading recent container output.
type logTailer interface {
	TailLogs(ctx context.Context, name string, lines int) (string, error)
}

func metricsAddr() string {
	// ref: eaf0399b760d
	if v := strings.TrimSpace(os.Getenv(metricsEnv)); v != "" {
		return v
	}
	return defaultMetricsAddr
}

func envDuration(name string, fallback time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name))); err == nil && d > 0 {
		return d
	}
	return fallback
}

func envInt(name string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && n > 0 {
		return n
	}
	return fallback
}

// health reports whether the connector holds a connection to Cloudflare, not merely whether it runs.
// Messages are fixed text: cloudflared output never reaches the status.
func (c *Controller) health(ctx context.Context, state *docker.ContainerState, justDeployed bool) reconcile.Result {
	var exit *docker.ExitState
	if insp, ok := c.runtime.(docker.ExitStateInspector); ok {
		if es, err := insp.InspectExitState(ctx, state.Name); err == nil {
			exit = es
		}
	}

	if state.Running && c.connectorReady(ctx, state.ID) {
		rejectedTokens.Delete(state.Name)
		note := ""
		if hostNetworked(state) {
			note = hostNetworkNote
		}
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Connected", Message: note,
		}}}
	}

	hash := state.Labels[configLabelKey]
	refused, _ := rejectedTokens.Load(state.Name)
	if c.tokenRejected(ctx, state.Name) {
		refused = hash
		rejectedTokens.Store(state.Name, hash)
	}
	if refused == hash {
		return unhealthy("BadToken", "Cloudflare refused the tunnel token; copy the token again from the Zero Trust dashboard and save it")
	}

	grace := envDuration(connectGraceEnv, defaultConnectGrace)
	young := justDeployed
	if exit != nil && !exit.StartedAt.IsZero() {
		young = c.now().Sub(exit.StartedAt) < grace
	}

	if exit != nil && exit.RestartCount >= envInt(crashEnv, defaultCrashLimit) && (!state.Running || young) {
		return unhealthy("CrashLooping", fmt.Sprintf("cloudflared keeps exiting (%d restarts, last exit code %d); check its container logs", exit.RestartCount, exit.ExitCode))
	}
	if !state.Running {
		msg := "cloudflared is not running; check its container logs"
		if exit != nil {
			msg = fmt.Sprintf("cloudflared is not running (exit code %d); check its container logs", exit.ExitCode)
		}
		return unhealthy("NotRunning", msg)
	}
	if young {
		return reconcile.Result{
			Conditions: []reconcile.Condition{{
				Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: ReasonConnecting,
				Message: "cloudflared is starting and has no connection to Cloudflare yet",
			}},
			RequeueAfter: envDuration(recheckEnv, defaultRecheck),
			KeyOnly:      true,
		}
	}
	return unhealthy("NotConnected", "cloudflared is running but has no connection to Cloudflare; check outbound access on port 7844 and that the tunnel still exists")
}

// connectorReady asks cloudflared's own /ready endpoint, so no metrics port is published.
func (c *Controller) connectorReady(ctx context.Context, id string) bool {
	ctx, cancel := context.WithTimeout(ctx, envDuration(checkTimeoutEnv, defaultCheckTimeout))
	defer cancel()
	out, err := c.runtime.Exec(ctx, id, []string{"cloudflared", "tunnel", "--metrics", metricsAddr(), "ready"})
	if err != nil {
		return false
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(io.Discard, out)
	return err == nil
}

func (c *Controller) tokenRejected(ctx context.Context, name string) bool {
	tailer, ok := c.runtime.(logTailer)
	if !ok {
		return false
	}
	tail, err := tailer.TailLogs(ctx, name, envInt(logLinesEnv, defaultLogLines))
	if err != nil {
		return false
	}
	tail = strings.ToLower(tail)
	for _, marker := range badTokenMarkers {
		if strings.Contains(tail, marker) {
			return true
		}
	}
	return false
}

func unhealthy(reason, message string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: message,
	}}}
}
