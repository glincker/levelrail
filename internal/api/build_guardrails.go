package api

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Enforcement states: whether this host can apply build CPU and memory caps.
const (
	enforcementAvailable = "available"
	enforcementMissing   = "not_enforced"
	enforcementUnknown   = "unknown"
)

// guardrailHost reports the control plane host's CPUs and memory in MiB; tests replace it.
var guardrailHost = func() (cpus, ramMB int) {
	total, _, err := telemetry.HostMemoryBytes()
	if err != nil {
		return runtime.NumCPU(), 0
	}
	return runtime.NumCPU(), int(total >> 20)
}

type guardrailCapacity struct {
	CPUs           int `json:"cpus"`
	RAMMB          int `json:"ram_mb"`
	AppsMB         int `json:"apps_mb"`
	ControlPlaneMB int `json:"control_plane_mb"`
	ReserveMB      int `json:"reserve_mb"`
	PoolMB         int `json:"pool_mb"`
}

type guardrailEnvelope struct {
	MaxConcurrent     int  `json:"max_concurrent"`
	MemoryMB          int  `json:"memory_mb"`
	CPUMillis         int  `json:"cpu_millis"`
	TimeoutSeconds    int  `json:"timeout_seconds"`
	MaxTimeoutSeconds int  `json:"max_timeout_seconds"`
	Exhausted         bool `json:"exhausted"`
}

// guardrailCeilings are the values no override should pass; 0 means the host size is unknown.
type guardrailCeilings struct {
	MaxConcurrent  int `json:"max_concurrent"`
	MemoryTotalMB  int `json:"memory_total_mb"`
	TimeoutSeconds int `json:"timeout_seconds"`
}

type guardrailEffective struct {
	buildLimitValues
	MaxWaitSeconds int  `json:"max_wait_seconds"`
	PressureShed   bool `json:"pressure_shed"`
}

type guardrailFinding struct {
	Field       string `json:"field"`
	Level       string `json:"level"`
	PastCeiling bool   `json:"past_ceiling"`
	Message     string `json:"message"`
}

type guardrailNode struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Local       bool               `json:"local"`
	Tier        string             `json:"tier"`
	Known       bool               `json:"known"`
	Level       string             `json:"level"`
	Enforcement string             `json:"enforcement"`
	Capacity    guardrailCapacity  `json:"capacity"`
	Envelope    guardrailEnvelope  `json:"envelope"`
	Ceilings    guardrailCeilings  `json:"ceilings"`
	Effective   guardrailEffective `json:"effective"`
	Findings    []guardrailFinding `json:"findings"`
}

type buildGuardrailsResponse struct {
	Level string          `json:"level"`
	Nodes []guardrailNode `json:"nodes"`
}

func (rt *Router) guardrailConfig(ctx context.Context) build.GuardrailConfig {
	// ref: 89cd1bbf7ecf
	rs := rt.runtimeSettings
	n := func(k string) int { return rs.Limit(ctx, k) }
	return build.GuardrailConfig{
		ReserveFloorMB: n(runtimesettings.KeyGuardrailReserveFloorMB), ReservePercent: n(runtimesettings.KeyGuardrailReservePercent),
		MinBuildMB: n(runtimesettings.KeyGuardrailMinBuildMB), CPUsPerSlot: n(runtimesettings.KeyGuardrailCPUsPerSlot),
		SlotMaxLarge: n(runtimesettings.KeyGuardrailSlotMaxLarge), SlotMaxDedicated: n(runtimesettings.KeyGuardrailSlotMaxDedicated),
		HardReserveMB: n(runtimesettings.KeyGuardrailHardReserveMB),
		SmallCPUs:     n(runtimesettings.KeyGuardrailSmallCPUs), SmallMB: n(runtimesettings.KeyGuardrailSmallMB),
		LargeCPUs: n(runtimesettings.KeyGuardrailLargeCPUs), LargeMB: n(runtimesettings.KeyGuardrailLargeMB),
		HardTimeout:      rs.Duration(ctx, runtimesettings.KeyGuardrailHardTimeout),
		TimeoutSmall:     rs.Duration(ctx, runtimesettings.KeyGuardrailTimeoutSmall),
		TimeoutMedium:    rs.Duration(ctx, runtimesettings.KeyGuardrailTimeoutMedium),
		TimeoutLarge:     rs.Duration(ctx, runtimesettings.KeyGuardrailTimeoutLarge),
		TimeoutDedicated: rs.Duration(ctx, runtimesettings.KeyGuardrailTimeoutDedicated),
	}
}

// guardrailLimits resolves the global limits the way the build limiter does, and which fields someone set.
func (rt *Router) guardrailLimits(ctx context.Context, cpus, ramMB int) (build.Limits, map[string]bool) {
	rs := rt.runtimeSettings
	env := build.LimitsFromEnv(os.LookupEnv)
	isSet := func(name string) bool { return os.Getenv(name) != "" }
	base := env
	slots := rs.Int(ctx, runtimesettings.KeyBuildMaxParallel)
	switch {
	case slots > 0:
		base.MaxConcurrent = slots
	case !isSet(build.EnvBuildMaxConcurrent):
		base.MaxConcurrent = build.ResolveMaxParallel(0, cpus, ramMB)
	}
	memMB, memPct := rs.Int(ctx, runtimesettings.KeyBuildsMemoryLimitMB), rs.Int(ctx, runtimesettings.KeyBuildMemoryPercent)
	base.MemoryMB = memMB
	if memMB <= 0 {
		base.MemoryMB = build.EffectiveMemoryPercentMB(memPct, ramMB, build.MemGuardFromEnv(os.LookupEnv))
	}
	cpuPct := rs.Int(ctx, runtimesettings.KeyBuildCPUPercent)
	base.CPUMillis = build.EffectiveCPUMillis(env.CPUMillis, cpuPct, cpus)
	eff, ov := resolveBuildLimits(ctx, rt.buildPerf, base)
	changed := func(key string, v int) bool {
		return slices.ContainsFunc(runtimesettings.Definitions(), func(d runtimesettings.Definition) bool {
			return d.Key == key && d.Default != strconv.Itoa(v)
		})
	}
	return eff, map[string]bool{
		build.FieldConcurrency: ov.MaxConcurrent != nil || isSet(build.EnvBuildMaxConcurrent) || slots > 0,
		build.FieldTimeout:     ov.TimeoutSeconds != nil || isSet(build.EnvBuildTimeout),
		build.FieldMemory:      ov.MemoryMB != nil || memMB > 0 || changed(runtimesettings.KeyBuildMemoryPercent, memPct),
		build.FieldCPU:         ov.CPUMillis != nil || env.CPUMillis > 0 || changed(runtimesettings.KeyBuildCPUPercent, cpuPct),
	}
}

// appsCommittedMB reserves for each app its configured limit or measured use, whichever is higher.
func appsCommittedMB(services []store.DesiredService, usedMB map[string]int, floorMB int) int {
	total := 0
	for _, s := range services {
		limit := 0
		if s.Resources != nil {
			limit = int(s.Resources.MemoryBytes>>20) * max(s.Replicas, 1)
		}
		mb := max(limit, usedMB[s.Name])
		if mb == 0 {
			mb = floorMB
		}
		total += mb
	}
	return total
}

// latestNodeValues maps resource id to the newest value of metric; empty without telemetry.
func (rt *Router) latestNodeValues(ctx context.Context, metric string) map[string]float64 {
	out := map[string]float64{}
	if rt.telemetry == nil {
		return out
	}
	samples, err := rt.latestByMetric(ctx, metric)
	if err != nil {
		rt.logger.Warn("api: build guardrails: read metric failed", slog.String("metric", metric), slog.String("error", err.Error()))
		return out
	}
	for _, s := range samples {
		out[s.ResourceID] = s.Value
	}
	return out
}

func buildEnforcement() string {
	if runtime.GOOS != "linux" {
		return enforcementMissing
	}
	root := os.Getenv(build.EnvBuildCgroupRoot)
	if root == "" {
		root = "/sys/fs/cgroup"
	}
	if _, err := os.Stat(filepath.Join(root, "cgroup.controllers")); err != nil { //nolint:gosec // operator set cgroup root, existence check only
		return enforcementMissing
	}
	return enforcementAvailable
}

func (rt *Router) buildGuardrails(ctx context.Context) (buildGuardrailsResponse, error) {
	var nodes []store.Node
	if rt.nodes != nil {
		list, err := rt.nodes.ListNodes(ctx)
		if err != nil {
			return buildGuardrailsResponse{}, err
		}
		nodes = list
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return buildGuardrailsResponse{}, err
	}
	placed := map[string][]store.DesiredService{}
	for _, s := range services {
		id := s.NodeID
		if id == rt.localNodeID {
			id = ""
		}
		placed[id] = append(placed[id], s)
	}
	usedMB := map[string]int{}
	for id, v := range rt.latestNodeValues(ctx, "memory_usage_bytes") {
		if name, ok := strings.CutPrefix(id, "service:"); ok {
			usedMB[name] = int(v) >> 20
		}
	}
	ramBytes := rt.latestNodeValues(ctx, telemetry.MetricMemoryTotalBytes)
	coreCounts := rt.latestNodeValues(ctx, telemetry.MetricHostCPUCores)

	cfg := rt.guardrailConfig(ctx)
	floor := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGuardrailAppFloorMB)
	cpus, ramMB := guardrailHost()
	limits, userSet := rt.guardrailLimits(ctx, cpus, ramMB)
	waitSeconds := rt.runtimeSettings.Int(ctx, runtimesettings.KeyBuildMaxWaitSeconds)
	wait := time.Duration(waitSeconds) * time.Second
	shed := rt.runtimeSettings.Bool(ctx, runtimesettings.KeyHostPressureEnabled) && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyHostPressureShedEnabled)

	local := store.Node{ID: rt.localNodeID, Name: "control plane", AcceptsAppWorkloads: true, AcceptsBuildWorkloads: true}
	var remote []store.Node
	for _, n := range nodes {
		switch {
		case rt.localNodeID != "" && n.ID == rt.localNodeID:
			local = n
		case n.AcceptsBuildWorkloads:
			remote = append(remote, n)
		}
	}

	out := buildGuardrailsResponse{Level: string(build.LevelSafe)}
	add := func(n store.Node, isLocal bool) {
		key := n.ID
		capacity := build.NodeCapacity{}
		enforcement := enforcementUnknown
		if isLocal {
			key = ""
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			capacity.CPUs, capacity.RAMMB, capacity.ControlPlaneMB = cpus, ramMB, int(mem.Sys>>20)
			enforcement = buildEnforcement()
		} else {
			capacity.CPUs = int(coreCounts[nodeResourceID(n.ID)])
			capacity.RAMMB = int(ramBytes[nodeResourceID(n.ID)]) >> 20
		}
		capacity.Dedicated = n.AcceptsBuildWorkloads && !n.AcceptsAppWorkloads && len(placed[key]) == 0
		capacity.AppsMB = appsCommittedMB(placed[key], usedMB, floor)
		p := build.ProfileNode(capacity, cfg)
		c := build.ClassifyLimits(p, build.GuardrailInput{Limits: limits, MaxWait: wait, CheckHost: isLocal, PressureShed: shed, UserSet: userSet})
		node := guardrailNode{
			ID: n.ID, Name: n.Name, Local: isLocal, Tier: string(p.Tier), Known: p.Known, Level: string(c.Level), Enforcement: enforcement,
			Capacity:  guardrailCapacity{CPUs: capacity.CPUs, RAMMB: capacity.RAMMB, AppsMB: capacity.AppsMB, ControlPlaneMB: capacity.ControlPlaneMB, ReserveMB: p.ReserveMB, PoolMB: p.PoolMB},
			Envelope:  guardrailEnvelope{MaxConcurrent: p.Slots, MemoryMB: p.PerBuildMB, CPUMillis: p.PerBuildCPUMillis, TimeoutSeconds: int(p.Timeout.Seconds()), MaxTimeoutSeconds: int(p.MaxTimeout.Seconds()), Exhausted: p.Exhausted},
			Ceilings:  guardrailCeilings{MaxConcurrent: p.CeilingSlots, MemoryTotalMB: p.CeilingMemoryMB, TimeoutSeconds: int(p.CeilingTimeout.Seconds())},
			Effective: guardrailEffective{buildLimitValues: toLimitValues(limits), MaxWaitSeconds: waitSeconds, PressureShed: shed},
			Findings:  []guardrailFinding{},
		}
		for _, f := range c.Findings {
			node.Findings = append(node.Findings, guardrailFinding{Field: f.Field, Level: string(f.Level), PastCeiling: f.PastCeiling, Message: f.Message})
		}
		out.Level = string(build.WorstLevel(build.Level(out.Level), c.Level))
		out.Nodes = append(out.Nodes, node)
	}
	add(local, true)
	for _, n := range remote {
		add(n, false)
	}
	return out, nil
}

// handleGetBuildGuardrails reports capacity and how the limits in effect compare; it changes nothing.
func (rt *Router) handleGetBuildGuardrails(w http.ResponseWriter, r *http.Request) {
	if rt.buildPerf == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "build guardrails are not available on this control plane")
		return
	}
	out, err := rt.buildGuardrails(r.Context())
	if err != nil {
		rt.internalError(w, "api: build guardrails failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
