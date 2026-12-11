package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// KindCPUPressure watches one CPU signal, named in Rule.Metric. Rule Threshold and ForDuration override the live settings when set.
const KindCPUPressure Kind = "cpu_pressure"

// CPU signals a KindCPUPressure rule can watch.
const (
	CPUSignalHostBusy  = "host_busy"
	CPUSignalHostSteal = "host_steal"
	CPUSignalContainer = "container"
	CPUSignalPlatform  = "platform"
)

const (
	// cpuCoverage is how much of the window samples must span, and the share of them that must agree.
	cpuCoverage      = 0.8
	cpuAgreement     = 0.9
	cpuStaleAfter    = 3 * time.Minute
	cpuMaxNotices    = 10
	stealExplanation = "this usually means the VPS provider is throttling this server or the host is oversold"
)

// ValidCPUSignal reports whether a rule metric names a CPU signal.
func ValidCPUSignal(s string) bool {
	// ref: 041327fbaa8d
	switch s {
	case CPUSignalHostBusy, CPUSignalHostSteal, CPUSignalContainer, CPUSignalPlatform:
		return true
	}
	return false
}

// CPUAlertPolicy is the live CPU alert settings, read every tick.
type CPUAlertPolicy struct {
	HostPercent, StealPercent, ContainerPercent, PlatformPercent float64
	HostWindow, StealWindow, ContainerWindow, PlatformWindow     time.Duration
	// HysteresisPercent lowers the recovery line below the firing line by this share of the threshold.
	HysteresisPercent float64
	Cooldown          time.Duration
}

func (p CPUAlertPolicy) limits(r Rule) (threshold float64, window time.Duration) {
	switch r.Metric {
	case CPUSignalHostBusy:
		threshold, window = p.HostPercent, p.HostWindow
	case CPUSignalHostSteal:
		threshold, window = p.StealPercent, p.StealWindow
	case CPUSignalContainer:
		threshold, window = p.ContainerPercent, p.ContainerWindow
	case CPUSignalPlatform:
		threshold, window = p.PlatformPercent, p.PlatformWindow
	}
	if r.Threshold > 0 {
		threshold = r.Threshold
	}
	if r.ForDuration > 0 {
		window = r.ForDuration
	}
	return threshold, window
}

// CPUSubject is one series a CPU rule watches.
type CPUSubject struct {
	Key, Label, ResourceID, Metric string
}

// CPUSubjectState carries hysteresis and cooldown between ticks.
type CPUSubjectState struct {
	Active    bool
	ClearedAt time.Time
}

// EvaluateCPUPressure fires while any subject has stayed over the line for the whole window, and recovers only after
// it stays under the lower recovery line for a whole window. Missing data keeps the previous state.
func EvaluateCPUPressure(ctx context.Context, subjects []CPUSubject, metrics MetricsSource, r Rule, p CPUAlertPolicy, prev map[string]CPUSubjectState, now time.Time) (Rule, []string, map[string]CPUSubjectState, error) {
	threshold, window := p.limits(r)
	next := r
	next.LastEvaluatedAt = &now
	if threshold <= 0 || window <= 0 {
		return advanceState(next, r, false, 0, now), nil, nil, nil
	}
	clearAt := threshold * (1 - min(max(p.HysteresisPercent, 0), 90)/100)
	states := make(map[string]CPUSubjectState, len(subjects))
	var notices []string
	var anyActive bool
	var maxValue *float64
	for _, s := range subjects {
		samples, err := metrics.QueryMetrics(ctx, s.ResourceID, s.Metric, now.Add(-window), now)
		if err != nil {
			return r, nil, prev, fmt.Errorf("alerting: evaluate rule %q: query %s: %w", r.ID, s.ResourceID, err)
		}
		st := prev[s.Key]
		// No state after a restart: a subject still above the recovery line is treated as already firing.
		if prev == nil && r.Firing {
			st.Active = len(samples) == 0 || share(samples, func(v float64) bool { return v >= clearAt }) >= cpuAgreement
		}
		if covers(samples, window, now) {
			switch {
			case st.Active && share(samples, func(v float64) bool { return v < clearAt }) >= cpuAgreement:
				st = CPUSubjectState{ClearedAt: now}
			case !st.Active && share(samples, func(v float64) bool { return v >= threshold }) >= cpuAgreement &&
				(st.ClearedAt.IsZero() || now.Sub(st.ClearedAt) >= p.Cooldown):
				st = CPUSubjectState{Active: true}
			}
		}
		states[s.Key] = st
		var latest *float64
		if len(samples) > 0 {
			v := samples[len(samples)-1].Value
			latest = &v
			if maxValue == nil || v > *maxValue {
				maxValue = &v
			}
		}
		if st.Active {
			anyActive = true
			notices = append(notices, cpuNotice(r.Metric, s.Label, latest, threshold, window))
		}
	}
	if len(notices) > cpuMaxNotices {
		notices = append(notices[:cpuMaxNotices], fmt.Sprintf("and %d more", len(notices)-cpuMaxNotices))
	}
	if maxValue != nil {
		next.LastValue = maxValue
	}
	return advanceState(next, r, anyActive, 0, now), notices, states, nil
}

func covers(samples []telemetry.Sample, window time.Duration, now time.Time) bool {
	if len(samples) < 2 {
		return false
	}
	first, last := samples[0].Timestamp, samples[len(samples)-1].Timestamp
	return now.Sub(first) >= time.Duration(float64(window)*cpuCoverage) && now.Sub(last) <= cpuStaleAfter
}

func share(samples []telemetry.Sample, match func(float64) bool) float64 {
	if len(samples) == 0 {
		return 0
	}
	n := 0
	for _, s := range samples {
		if match(s.Value) {
			n++
		}
	}
	return float64(n) / float64(len(samples))
}

func cpuNotice(signal, label string, latest *float64, threshold float64, window time.Duration) string {
	now := "no recent reading"
	if latest != nil {
		now = "now " + footprint.FormatCPUPercent(*latest)
	}
	unit := "of one core"
	if signal == CPUSignalHostBusy {
		unit = "busy"
	}
	if signal == CPUSignalHostSteal {
		unit = "stolen by the hypervisor"
	}
	msg := fmt.Sprintf("%s: CPU over %.0f%% %s for %s (%s)", label, threshold, unit, strings.TrimSuffix(window.String(), "0s"), now)
	if signal == CPUSignalHostSteal {
		msg += "; " + stealExplanation
	}
	return msg
}

type cpuStates struct {
	mu sync.Mutex
	m  map[string]map[string]CPUSubjectState
}

// SetCPUAlerts enables cpu_pressure rules with a live settings reader.
func (e *Engine) SetCPUAlerts(policy func() CPUAlertPolicy) { e.cpuPolicy = policy }

// SetLocalCPUNode adds this host to the host CPU rules; meshNodeID is empty with mesh off.
func (e *Engine) SetLocalCPUNode(meshNodeID string) {
	e.localCPUNode = strings.TrimPrefix(telemetry.LocalNodeResourceID(meshNodeID), "node:")
}

func (e *Engine) evaluateCPURule(ctx context.Context, r Rule, now time.Time) (Rule, []string, error) {
	subjects, err := e.cpuSubjects(ctx, r)
	if err != nil {
		return r, nil, err
	}
	e.cpu.mu.Lock()
	prev := e.cpu.m[r.ID]
	e.cpu.mu.Unlock()
	store, persisted := e.rules.(cpuStateStore)
	if prev == nil && persisted {
		if prev, err = store.LoadCPUState(ctx, r.ID); err != nil {
			return r, nil, err
		}
	}
	next, notices, states, err := EvaluateCPUPressure(ctx, subjects, e.metrics, r, e.cpuPolicy(), prev, now)
	if err != nil {
		return r, nil, err
	}
	if persisted && states != nil && !maps.Equal(prev, states) {
		if err := store.SaveCPUState(ctx, r.ID, states); err != nil {
			return r, nil, err
		}
	}
	e.cpu.mu.Lock()
	defer e.cpu.mu.Unlock()
	if e.cpu.m == nil {
		e.cpu.m = map[string]map[string]CPUSubjectState{}
	}
	e.cpu.m[r.ID] = states
	return next, notices, nil
}

// cpuSubjects lists what a rule watches; a rule on one app or node resource is narrowed to it.
func (e *Engine) cpuSubjects(ctx context.Context, r Rule) ([]CPUSubject, error) {
	var out []CPUSubject
	switch r.Metric {
	case CPUSignalPlatform:
		out = []CPUSubject{
			{Key: "control-plane", Label: "control plane", ResourceID: telemetry.PlatformCPUResourceID, Metric: telemetry.MetricControlPlaneCPUPercent},
			{Key: "dockerd", Label: "dockerd", ResourceID: telemetry.PlatformCPUResourceID, Metric: telemetry.MetricDockerdCPUPercent},
		}
		return out, nil
	case CPUSignalHostBusy, CPUSignalHostSteal:
		var nodes []store.Node
		if e.nodes != nil {
			var err error
			if nodes, err = e.nodes.ListNodes(ctx); err != nil {
				return nil, fmt.Errorf("alerting: evaluate rule %q: list nodes: %w", r.ID, err)
			}
		}
		if e.localCPUNode != "" && !slices.ContainsFunc(nodes, func(n store.Node) bool { return n.ID == e.localCPUNode }) {
			nodes = append(slices.Clip(nodes), store.Node{ID: e.localCPUNode, Name: "this server"})
		}
		metric := telemetry.MetricHostCPUBusyPercent
		if r.Metric == CPUSignalHostSteal {
			metric = telemetry.MetricHostCPUStealPercent
		}
		for _, n := range nodes {
			label := n.Name
			if label == "" {
				label = n.ID
			}
			out = append(out, CPUSubject{Key: n.ID, Label: label, ResourceID: nodeDiskResourceID(n.ID), Metric: metric})
		}
	case CPUSignalContainer:
		if e.services == nil {
			return nil, nil
		}
		services, err := e.services.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("alerting: evaluate rule %q: list services: %w", r.ID, err)
		}
		for _, s := range services {
			out = append(out, CPUSubject{Key: s.Name, Label: "app " + s.Name, ResourceID: "service:" + s.Name, Metric: nodeResourceUsageCPUMetric})
		}
	default:
		e.logger.Warn("alerting: cpu rule names an unknown signal", slog.String("rule_id", r.ID), slog.String("signal", r.Metric))
		return nil, nil
	}
	if r.ResourceID == "" || r.ResourceID == DefaultRuleResource {
		return out, nil
	}
	for _, s := range out {
		if s.ResourceID == r.ResourceID {
			return []CPUSubject{s}, nil
		}
	}
	return nil, nil
}
