package buildahdriver

import (
	"context"
	"strings"
	"time"
)

const cleanupTimeout = 30 * time.Second

// containerIDs lists the working container ids buildah currently holds, or nil when the probe fails.
func containerIDs(ctx context.Context, binary string) map[string]bool {
	out, err := runCapture(ctx, binary, []string{"containers", "--quiet"})
	if err != nil {
		return nil
	}
	ids := map[string]bool{}
	for _, id := range strings.Fields(out) {
		ids[id] = true
	}
	return ids
}

// removeNewContainers deletes working containers created since before, because a killed build never removes its own.
// It does nothing while another build of this driver runs, since their containers cannot be told apart.
func (d *Driver) removeNewContainers(before map[string]bool) {
	if before == nil || d.running.Load() > 1 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	var stale []string
	for id := range containerIDs(ctx, d.cfg.Binary) {
		if !before[id] {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		_, _ = runCapture(ctx, d.cfg.Binary, append([]string{"rm"}, stale...))
	}
}
