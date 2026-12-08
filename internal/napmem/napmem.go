// Package napmem moves a napping container's memory to swap through its cgroup.
// It only asks the kernel to reclaim; it never creates or changes host swap.
package napmem

import (
	"errors"
	"syscall"
)

// Host is the cgroup access reclaim needs.
type Host interface {
	// SwapActive reports whether the host has swap to move memory into.
	SwapActive() bool
	// Dir returns the container's cgroup, false when it cannot be told for sure.
	Dir(containerID string) (string, bool)
	// Frozen reports whether the cgroup is paused right now.
	Frozen(dir string) bool
	Current(dir string) (int64, error)
	Reclaim(dir string, bytes int64) error
}

// DefaultChunkBytes bounds one reclaim write, so a wake is noticed between writes.
const DefaultChunkBytes int64 = 64 << 20

// Release reclaims each paused container in chunks of at most chunk bytes and
// returns the bytes measured as freed. It stops once live reports the nap over.
// False means nothing was freed, whatever the reason.
func Release(h Host, containerIDs []string, chunk int64, live func() bool) (int64, bool) {
	// ref: f4343d9caeb6
	if !h.SwapActive() {
		return 0, false
	}
	if chunk <= 0 {
		chunk = DefaultChunkBytes
	}
	var freed int64
	for _, id := range containerIDs {
		freed += releaseOne(h, id, chunk, live)
	}
	return freed, freed > 0
}

func releaseOne(h Host, id string, chunk int64, live func() bool) int64 {
	dir, ok := h.Dir(id)
	if !ok {
		return 0
	}
	before, err := h.Current(dir)
	if err != nil || before <= 0 {
		return 0
	}
	last := before
	for asked := int64(0); asked < before; asked += chunk {
		// A container woken since the nap must keep its memory.
		if (live != nil && !live()) || !h.Frozen(dir) {
			break
		}
		// EAGAIN means the kernel reclaimed part of it, which the next read measures.
		if err := h.Reclaim(dir, min(chunk, before-asked)); err != nil && !errors.Is(err, syscall.EAGAIN) {
			break
		}
		now, err := h.Current(dir)
		if err != nil || now >= last {
			break
		}
		last = now
	}
	return before - last
}
