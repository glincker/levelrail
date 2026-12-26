package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const invalidResourcesCode = "invalid_resources"

// resourcesError is a rejected resources block, answered with its own code.
type resourcesError struct{ msg string }

func (e resourcesError) Error() string { return e.msg }

// validateServiceResources mirrors the compose limits: a negative value would
// lower quota usage, and an uncapped shm is tmpfs no mem_limit bounds.
func validateServiceResources(r *store.ServiceResources) error {
	return validateServiceResourcesChange(r, nil)
}

// validateServiceResourcesChange skips the Docker memory rules for values already stored, so an old bad
// pair does not block unrelated edits.
func validateServiceResourcesChange(r, stored *store.ServiceResources) error {
	if r == nil {
		return nil
	}
	for _, f := range []struct {
		name string
		v    int64
	}{
		{"memory_bytes", r.MemoryBytes},
		{"nano_cpus", r.NanoCPUs},
		{"swap_memory_bytes", r.SwapMemoryBytes},
		{"shm_size_bytes", r.ShmSizeBytes},
		{"io_read_bps", r.IOReadBps},
		{"io_write_bps", r.IOWriteBps},
		{"net_mbit", r.NetMbit},
	} {
		if f.v < 0 {
			return resourcesError{fmt.Sprintf("resources.%s must not be negative", f.name)}
		}
	}
	// A request above its limit would reserve capacity the container can never use.
	if r.RequestMemoryBytes < 0 || r.RequestNanoCPUs < 0 {
		return resourcesError{"resources.request_memory_bytes and request_nano_cpus must not be negative"}
	}
	if r.MemoryBytes > 0 && r.RequestMemoryBytes > r.MemoryBytes {
		return resourcesError{fmt.Sprintf("resources.request_memory_bytes %d is above memory_bytes %d", r.RequestMemoryBytes, r.MemoryBytes)}
	}
	if r.NanoCPUs > 0 && r.RequestNanoCPUs > r.NanoCPUs {
		return resourcesError{fmt.Sprintf("resources.request_nano_cpus %d is above nano_cpus %d", r.RequestNanoCPUs, r.NanoCPUs)}
	}
	if r.GPU != nil && r.GPU.Count < -1 {
		return resourcesError{"resources.gpu.count must be -1 (every GPU) or more"}
	}
	if limit := compose.MaxShmBytes(); r.ShmSizeBytes > limit {
		return resourcesError{fmt.Sprintf("resources.shm_size_bytes %d is above the %d byte limit (APP_COMPOSE_MAX_SHM_BYTES)", r.ShmSizeBytes, limit)}
	}
	return checkDockerMemory(r, stored)
}

// checkDockerMemory rejects what Docker would only refuse at deploy.
func checkDockerMemory(r, stored *store.ServiceResources) error {
	sameMemory := stored != nil && stored.MemoryBytes == r.MemoryBytes
	if !sameMemory && r.MemoryBytes > 0 && r.MemoryBytes < dockerMinMemoryBytes {
		return resourcesError{fmt.Sprintf("resources.memory_bytes %d is under the %d byte minimum Docker accepts", r.MemoryBytes, dockerMinMemoryBytes)}
	}
	if sameMemory && stored.SwapMemoryBytes == r.SwapMemoryBytes {
		return nil
	}
	if r.MemoryBytes > 0 && r.SwapMemoryBytes > 0 && r.SwapMemoryBytes < r.MemoryBytes {
		return resourcesError{fmt.Sprintf("resources.swap_memory_bytes %d is below memory_bytes %d, it is memory plus swap combined", r.SwapMemoryBytes, r.MemoryBytes)}
	}
	return nil
}

// swapForMemory moves a stored memory plus swap limit with the memory limit, keeping its headroom.
func swapForMemory(oldMemory, newMemory, swap int64) int64 {
	if swap <= 0 || newMemory <= 0 || newMemory == oldMemory {
		return swap
	}
	var headroom int64
	if oldMemory > 0 && swap > oldMemory {
		headroom = swap - oldMemory
	}
	return newMemory + headroom
}

// checkThroughputCaps rejects io and net values above the live operator ceilings; 0 means no ceiling.
func (rt *Router) checkThroughputCaps(ctx context.Context, r *store.ServiceResources) error {
	if r == nil || rt.runtimeSettings == nil {
		return nil
	}
	for _, c := range []struct {
		name, key string
		v         int64
	}{
		{"io_read_bps", runtimesettings.KeyAppsMaxIOBps, r.IOReadBps},
		{"io_write_bps", runtimesettings.KeyAppsMaxIOBps, r.IOWriteBps},
		{"net_mbit", runtimesettings.KeyAppsMaxNetMbit, r.NetMbit},
	} {
		if limit := int64(rt.runtimeSettings.Int(ctx, c.key)); limit > 0 && c.v > limit {
			return resourcesError{fmt.Sprintf("resources.%s %d is above the %d limit (setting %s)", c.name, c.v, limit, c.key)}
		}
	}
	return nil
}

func writeAppInvalid(w http.ResponseWriter, err error) {
	var re resourcesError
	if errors.As(err, &re) {
		writeCodedError(w, http.StatusBadRequest, invalidResourcesCode, re.msg)
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}
