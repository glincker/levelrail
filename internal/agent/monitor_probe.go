package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/monitor"
)

// CapMonitorProbe means the agent runs uptime checks of monitor targets from its node.
const CapMonitorProbe = "monitor_probe"

// Wire bounds for one monitor probe request.
const (
	maxMonitorURLBytes  = 2048
	maxMonitorExpect    = 32
	maxMonitorRedirects = 20
)

// Defaults apply only when the APP_AGENT_MONITOR_PROBE_* variables are unset.
const (
	defaultMonitorProbeConcurrency = 4
	defaultMonitorProbeMaxTimeout  = monitor.DefaultMaxTimeout
)

var (
	errMonitorProbeBounds = errors.New("agent: monitor probe request out of bounds")
	errMonitorProbeBusy   = errors.New("agent: monitor probe slots are full")
)

// monitorCheckers holds one checker per redirect limit, so connection pools are not rebuilt per probe.
var monitorCheckers sync.Map

func monitorChecker(cfg monitor.Config) *monitor.Checker {
	// ref: f01e450dd97c
	if c, ok := monitorCheckers.Load(cfg.MaxRedirects); ok {
		return c.(*monitor.Checker)
	}
	c, _ := monitorCheckers.LoadOrStore(cfg.MaxRedirects, monitor.NewNodeChecker(cfg))
	return c.(*monitor.Checker)
}

// acquireProbeSlot waits for a free slot until the request deadline.
func acquireProbeSlot(ctx context.Context, slots chan struct{}, timeout time.Duration) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout+monitor.RemoteSlack)
		defer cancel()
	}
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return errMonitorProbeBusy
	}
}

var monitorProbeSlots = make(chan struct{}, monitorProbeConcurrency())

func monitorProbeConcurrency() int {
	if n, err := strconv.Atoi(os.Getenv("APP_AGENT_MONITOR_PROBE_CONCURRENCY")); err == nil && n > 0 {
		return n
	}
	return defaultMonitorProbeConcurrency
}

func monitorProbeMaxTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("APP_AGENT_MONITOR_PROBE_MAX_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	return defaultMonitorProbeMaxTimeout
}

// executeMonitorProbe runs one bounded check. The node checker applies its own address guard.
func executeMonitorProbe(ctx context.Context, req *agentpb.MonitorProbeRequest) (*agentpb.MonitorProbeResponse, error) {
	m, cfg, err := monitorFromProbe(req)
	if err != nil {
		return nil, err
	}
	if err := acquireProbeSlot(ctx, monitorProbeSlots, m.Timeout); err != nil {
		return nil, err
	}
	defer func() { <-monitorProbeSlots }()
	r := monitorChecker(cfg).Check(ctx, m, nil)
	return &agentpb.MonitorProbeResponse{Ok: r.OK, LatencyMs: int64(r.LatencyMS),
		Code: int32(r.Code), Reason: r.Reason}, nil //nolint:gosec // an HTTP status code
}

func monitorFromProbe(req *agentpb.MonitorProbeRequest) (monitor.Monitor, monitor.Config, error) {
	cfg := monitor.Config{BodyMaxBytes: monitor.DefaultBodyMaxBytes, UserAgent: "monitor",
		MaxRedirects: min(max(int(req.GetMaxRedirects()), 0), maxMonitorRedirects)}
	timeout := time.Duration(req.GetTimeoutNs())
	if limit := monitorProbeMaxTimeout(); timeout <= 0 || timeout > limit {
		timeout = limit
	}
	m := monitor.Monitor{Kind: req.GetKind(), Timeout: timeout, Spec: monitor.Spec{
		URL: req.GetUrl(), Method: req.GetMethod(), Host: req.GetHost(), Port: int(req.GetPort()),
		Contains: req.GetContains(), FollowRedirects: req.GetFollowRedirects()}}
	if len(m.Spec.URL) > maxMonitorURLBytes || len(m.Spec.Host) > maxMonitorURLBytes ||
		len(m.Spec.Contains) > cfg.BodyMaxBytes || len(req.GetExpect()) > maxMonitorExpect {
		return m, cfg, errMonitorProbeBounds
	}
	for _, r := range req.GetExpect() {
		m.Spec.Expect = append(m.Spec.Expect, monitor.StatusRange{Min: int(r.GetMin()), Max: int(r.GetMax())})
	}
	if err := monitor.ValidateProbeSpec(m, cfg); err != nil {
		return m, cfg, fmt.Errorf("agent: monitor probe: %w", err)
	}
	return m, cfg, nil
}

// ProbeMonitor asks this node's agent to check m. An agent without the capability is unsupported, never down.
func (t *GRPCTransport) ProbeMonitor(ctx context.Context, m monitor.Monitor, maxRedirects int) (monitor.Result, error) {
	if !t.caps.has(CapMonitorProbe) {
		return monitor.Result{}, monitor.ErrLocationUnsupported
	}
	req := &agentpb.MonitorProbeRequest{Kind: m.Kind, Url: m.Spec.URL, Method: m.Spec.Method, Host: m.Spec.Host,
		Port: int32(m.Spec.Port), Contains: m.Spec.Contains, FollowRedirects: m.Spec.FollowRedirects, //nolint:gosec // validated port
		TimeoutNs: int64(m.Timeout), MaxRedirects: int32(maxRedirects)} //nolint:gosec // operator redirect limit
	for _, r := range m.Spec.Expect {
		req.Expect = append(req.Expect, &agentpb.MonitorStatusRange{Min: int32(r.Min), Max: int32(r.Max)}) //nolint:gosec // validated status codes
	}
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_MonitorProbe{MonitorProbe: req}})
	if err != nil {
		return monitor.Result{}, fmt.Errorf("%w: %w", monitor.ErrLocationUnreachable, err)
	}
	got := resp.GetMonitorProbe()
	if got == nil {
		return monitor.Result{}, fmt.Errorf("%w: empty response", monitor.ErrLocationUnreachable)
	}
	return monitor.Result{MonitorID: m.ID, OK: got.GetOk(), LatencyMS: int(got.GetLatencyMs()),
		Code: int(got.GetCode()), Reason: got.GetReason()}, nil
}

type monitorTransport interface {
	ProbeMonitor(ctx context.Context, m monitor.Monitor, maxRedirects int) (monitor.Result, error)
}

// MonitorProber runs monitor checks from nodes through the registry.
type MonitorProber struct {
	Registry     *Registry
	MaxRedirects int
}

// ProbeFrom implements monitor.RemoteProber.
func (p MonitorProber) ProbeFrom(ctx context.Context, nodeID string, m monitor.Monitor) (monitor.Result, error) {
	t, err := p.Registry.Resolve(nodeID)
	if err != nil {
		return monitor.Result{}, fmt.Errorf("%w: %w", monitor.ErrLocationUnreachable, err)
	}
	mt, ok := t.(monitorTransport)
	if !ok {
		return monitor.Result{}, monitor.ErrLocationUnsupported
	}
	return mt.ProbeMonitor(ctx, m, p.MaxRedirects)
}

var _ monitor.RemoteProber = MonitorProber{}
