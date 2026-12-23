package docker

import (
	"context"
	"log/slog"

	"github.com/docker/docker/api/types/container"
)

// CPUQuotaReporter is implemented by runtimes that know whether their host can cap CPU time.
type CPUQuotaReporter interface {
	CPUQuotaUnsupported(ctx context.Context) bool
}

// CPUWeightMessage says what a CPU limit means on a host without CPU quota.
const CPUWeightMessage = "this host's kernel has no CPU quota support, so the CPU limit is applied as a relative CPU weight: it only takes effect when CPUs are busy and is not a hard cap"

const (
	quotaUnknown int32 = iota
	quotaSupported
	quotaUnsupported
)

const (
	sharesPerCPU = 1024
	minCPUShares = 2
	maxCPUShares = 262144
)

// CPUQuotaUnsupported reports whether /info says NanoCPUs cannot be enforced.
// An unreachable daemon counts as supported and is asked again next time.
func (c *Client) CPUQuotaUnsupported(ctx context.Context) bool {
	state := c.cpuQuota.Load()
	if state == quotaUnknown {
		if c.cli == nil {
			return false
		}
		caps, err := c.HostCapabilities(ctx)
		if err != nil {
			return false
		}
		state = quotaSupported
		if !caps.CPUQuota {
			state = quotaUnsupported
		}
		c.cpuQuota.Store(state)
	}
	return state == quotaUnsupported
}

func cpuSharesFor(nanoCPUs int64) int64 {
	shares := int64(float64(nanoCPUs) / 1e9 * sharesPerCPU)
	return min(max(shares, minCPUShares), maxCPUShares)
}

// weightCPULimit swaps a CPU quota the kernel would reject for CPU shares.
func (c *Client) weightCPULimit(ctx context.Context, name string, r *container.Resources) {
	if r.NanoCPUs <= 0 || !c.CPUQuotaUnsupported(ctx) {
		return
	}
	if r.CPUShares == 0 {
		r.CPUShares = cpuSharesFor(r.NanoCPUs)
	}
	slog.Warn("docker: "+CPUWeightMessage, slog.String("container", name),
		slog.Float64("cpu_limit", float64(r.NanoCPUs)/1e9), slog.Int64("cpu_shares", r.CPUShares))
	r.NanoCPUs = 0
}

// CPUQuotaMissing answers for a workload on nodeID: the local runtime knows
// itself, a remote transport cannot, so remote asks the node's own report.
func CPUQuotaMissing(ctx context.Context, rt Runtime, nodeID string, remote func(nodeID string) bool) bool {
	if r, ok := rt.(CPUQuotaReporter); ok {
		return r.CPUQuotaUnsupported(ctx)
	}
	return remote != nil && nodeID != "" && remote(nodeID)
}
