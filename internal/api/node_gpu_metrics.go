package api

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

var cgroupContainerID = lazyre.New(`[0-9a-f]{64}`)

// WithGPUMetrics adds the live per container GPU memory view of this host.
func WithGPUMetrics(runner gpu.Runner, containerNames ContainerNamer) Option {
	// ref: a0961bb1d23f
	return func(rt *Router) { rt.gpuRunner, rt.gpuContainers = runner, containerNames }
}

type gpuProcessResource struct {
	Container string  `json:"container"`
	VRAMMiB   float64 `json:"vram_mib"`
}

type gpuMetricsResource struct {
	Available bool                 `json:"available"`
	Metrics   []hostIOMetric       `json:"metrics"`
	Processes []gpuProcessResource `json:"processes"`
}

func (rt *Router) registerGPUMetricRoutes(mux *http.ServeMux) {
	// GPU utilisation, memory and temperature of one server, and which containers hold GPU memory.
	mux.HandleFunc("GET /api/v1/nodes/{id}/gpu-metrics", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeGPUMetrics))
}

func (rt *Router) handleGetNodeGPUMetrics(w http.ResponseWriter, r *http.Request) {
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: gpu metrics: load node failed", err, slog.String("node_id", id))
		return
	}
	res := gpuMetricsResource{Metrics: []hostIOMetric{}, Processes: []gpuProcessResource{}}
	now := time.Now()
	for _, d := range []struct{ metric, key string }{
		{telemetry.MetricHostGPUUtilPercent, ""},
		{telemetry.MetricHostGPUVRAMPercent, runtimesettings.KeyGPUVRAMWarnPercent},
		{telemetry.MetricHostGPUTempCelsius, runtimesettings.KeyGPUTempWarnCelsius},
	} {
		samples, err := rt.telemetry.QueryMetrics(r.Context(), nodeResourceID(id), d.metric, now.Add(-hostIOWindow), now)
		if err != nil {
			rt.internalError(w, "api: gpu metrics: query failed", err, slog.String("node_id", id))
			return
		}
		if len(samples) == 0 {
			continue
		}
		m := hostIOMetric{Metric: d.metric, Threshold: rt.hostIOThreshold(r.Context(), d.key), Values: make([]float64, len(samples))}
		var sum float64
		for i, s := range samples {
			m.Values[i] = s.Value
			sum += s.Value
		}
		m.Latest, m.Average = samples[len(samples)-1].Value, sum/float64(len(samples))
		m.Warn = m.Threshold > 0 && m.Average >= float64(m.Threshold)
		res.Metrics = append(res.Metrics, m)
	}
	res.Available = len(res.Metrics) > 0
	if res.Available && rt.isLocalNode(id) && rt.gpuRunner != nil {
		res.Processes = rt.gpuProcesses(r)
	}
	writeJSON(w, http.StatusOK, res)
}

// gpuProcesses sums GPU memory by container, largest first.
func (rt *Router) gpuProcesses(r *http.Request) []gpuProcessResource {
	names, err := rt.gpuContainers.ContainerNames(r.Context())
	if err != nil {
		rt.logger.Warn("api: gpu metrics: list containers failed", slog.String("error", err.Error()))
	}
	sums := map[string]float64{}
	for _, p := range gpu.Processes(r.Context(), rt.gpuRunner) {
		name := "host"
		if b, err := os.ReadFile("/proc/" + strconv.Itoa(p.PID) + "/cgroup"); err == nil {
			if n := names[cgroupContainerID.FindString(string(b))]; n != "" {
				name = n
			}
		}
		sums[name] += p.VRAMMiB
	}
	out := []gpuProcessResource{}
	for name, mib := range sums {
		out = append(out, gpuProcessResource{Container: name, VRAMMiB: mib})
	}
	slices.SortFunc(out, func(a, b gpuProcessResource) int {
		if a.VRAMMiB != b.VRAMMiB {
			return int(b.VRAMMiB - a.VRAMMiB)
		}
		return strings.Compare(a.Container, b.Container)
	})
	return out
}
