package api

import (
	"context"

	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Query strings are refused so the probe path stays one plain URL path.
var k8sReadinessPathRe = lazyre.New(`^/[A-Za-z0-9._~!$&'()*+,;=:@%/-]{0,255}$`)

// k8sResourceOverrides carries the optional per-deploy requests and limits.
type k8sResourceOverrides struct {
	CPURequest    string `json:"cpu_request,omitempty"`
	CPULimit      string `json:"cpu_limit,omitempty"`
	MemoryRequest string `json:"memory_request,omitempty"`
	MemoryLimit   string `json:"memory_limit,omitempty"`
}

// mergeK8sResources lays a request's overrides over the setting defaults and checks them
// against the k8s.max_cpu and k8s.max_memory caps. It returns a refusal message or "".
func (rt *Router) mergeK8sResources(ctx context.Context, def k8sconn.Resources, o k8sResourceOverrides) (k8sconn.Resources, string) {
	out := def
	for _, f := range []struct {
		dst *string
		src string
	}{{&out.CPURequest, o.CPURequest}, {&out.CPULimit, o.CPULimit}, {&out.MemoryRequest, o.MemoryRequest}, {&out.MemoryLimit, o.MemoryLimit}} {
		if f.src == "" {
			continue
		}
		if !runtimesettings.ValidK8sQuantity(f.src) {
			return def, "cpu and memory values must be Kubernetes quantities such as 250m or 512Mi"
		}
		*f.dst = f.src
	}
	// A lower limit alone drags the default request down with it.
	if o.CPULimit != "" && o.CPURequest == "" && k8sCPULess(out.CPULimit, out.CPURequest) {
		out.CPURequest = out.CPULimit
	}
	if o.MemoryLimit != "" && o.MemoryRequest == "" && k8sMemLess(out.MemoryLimit, out.MemoryRequest) {
		out.MemoryRequest = out.MemoryLimit
	}
	maxCPU, errC := k8sconn.CPUMillis(rt.runtimeSettings.String(ctx, runtimesettings.KeyK8sMaxCPU))
	maxMem, errM := k8sconn.MemoryBytes(rt.runtimeSettings.String(ctx, runtimesettings.KeyK8sMaxMemory))
	cpuLim, e1 := k8sconn.CPUMillis(out.CPULimit)
	cpuReq, e2 := k8sconn.CPUMillis(out.CPURequest)
	memLim, e3 := k8sconn.MemoryBytes(out.MemoryLimit)
	memReq, e4 := k8sconn.MemoryBytes(out.MemoryRequest)
	switch {
	case errC != nil || errM != nil:
		return def, "the k8s.max_cpu and k8s.max_memory settings are not valid quantities"
	case e1 != nil || e2 != nil || e3 != nil || e4 != nil:
		return def, "cpu and memory values must be Kubernetes quantities such as 250m or 512Mi"
	case cpuReq > cpuLim || memReq > memLim:
		return def, "a cpu or memory request is larger than its limit"
	case cpuLim > maxCPU:
		return def, "cpu limit is over the cap set by k8s.max_cpu"
	case memLim > maxMem:
		return def, "memory limit is over the cap set by k8s.max_memory"
	}
	return out, ""
}

func k8sCPULess(a, b string) bool {
	x, e1 := k8sconn.CPUMillis(a)
	y, e2 := k8sconn.CPUMillis(b)
	return e1 == nil && e2 == nil && x < y
}

func k8sMemLess(a, b string) bool {
	x, e1 := k8sconn.MemoryBytes(a)
	y, e2 := k8sconn.MemoryBytes(b)
	return e1 == nil && e2 == nil && x < y
}
