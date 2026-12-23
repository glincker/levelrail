package docker

import (
	"context"
	"log/slog"

	"github.com/docker/docker/api/types/container"
)

// CPULimitSupport is how a host enforces a container's CPU limit.
type CPULimitSupport int32

// The zero value is a host that was not asked yet, treated as a hard cap.
const (
	CPULimitUnknown CPULimitSupport = iota
	CPULimitHard
	CPULimitWeight
	CPULimitNone
)

// CPULimitSupportOf ranks what a daemon's /info says about CPU limits.
func CPULimitSupportOf(quota, shares bool) CPULimitSupport {
	switch {
	case quota:
		return CPULimitHard
	case shares:
		return CPULimitWeight
	default:
		return CPULimitNone
	}
}

// Message explains a limit that is not a hard cap, empty when it is one.
func (s CPULimitSupport) Message() string {
	switch s {
	case CPULimitWeight:
		return "this host's kernel has no CPU quota support, so the CPU limit is applied as a relative CPU weight: it only takes effect when CPUs are busy and is not a hard cap"
	case CPULimitNone:
		return "the CPU limit is not enforced: this host's kernel supports neither CPU quota nor CPU shares"
	default:
		return ""
	}
}

// CPULimitReporter is implemented by runtimes that know how their host limits CPU time.
type CPULimitReporter interface {
	CPULimitSupport(ctx context.Context) CPULimitSupport
}

const (
	sharesPerCPU = 1024
	minCPUShares = 2
	maxCPUShares = 262144
)

// CPULimitSupport reads /info once. An unreachable daemon answers unknown and
// is asked again next time.
func (c *Client) CPULimitSupport(ctx context.Context) CPULimitSupport {
	state := CPULimitSupport(c.cpuLimit.Load())
	if state == CPULimitUnknown && c.cli != nil {
		caps, err := c.HostCapabilities(ctx)
		if err != nil {
			return CPULimitUnknown
		}
		state = CPULimitSupportOf(caps.CPUQuota, caps.CPUShares)
		c.cpuLimit.Store(int32(state))
	}
	return state
}

func cpuSharesFor(nanoCPUs int64) int64 {
	shares := int64(float64(nanoCPUs) / 1e9 * sharesPerCPU)
	return min(max(shares, minCPUShares), maxCPUShares)
}

// weightCPULimit swaps a CPU quota the kernel would reject for CPU shares, or
// drops it when the kernel has neither.
func (c *Client) weightCPULimit(ctx context.Context, name string, r *container.Resources) {
	if r.NanoCPUs <= 0 {
		return
	}
	support := c.CPULimitSupport(ctx)
	message := support.Message()
	if message == "" {
		return
	}
	if support == CPULimitWeight && r.CPUShares == 0 {
		r.CPUShares = cpuSharesFor(r.NanoCPUs)
	}
	slog.Warn("docker: "+message, slog.String("container", name),
		slog.Float64("cpu_limit", float64(r.NanoCPUs)/1e9), slog.Int64("cpu_shares", r.CPUShares))
	r.NanoCPUs = 0
}

// CPULimitSupportFor answers for a workload on nodeID: the local runtime knows
// itself, a remote transport cannot, so remote asks the node's own report.
func CPULimitSupportFor(ctx context.Context, rt Runtime, nodeID string, remote func(nodeID string) CPULimitSupport) CPULimitSupport {
	if r, ok := rt.(CPULimitReporter); ok {
		return r.CPULimitSupport(ctx)
	}
	if remote == nil || nodeID == "" {
		return CPULimitUnknown
	}
	return remote(nodeID)
}
