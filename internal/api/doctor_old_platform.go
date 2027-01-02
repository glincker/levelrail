package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/humanfmt"
)

// doctorCheckOldPlatform warns when a Coolify left behind by a migration still runs here. It stops nothing.
func (rt *Router) doctorCheckOldPlatform(ctx context.Context) doctorCheckResource {
	// ref: 33d7db600a8e
	const code, name = "old_platform", "Old platform"
	unknown := doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Containers on this host could not be listed."}
	runtime, ok := rt.localDockerRuntime()
	if !ok {
		return unknown
	}
	list, err := runtime.ListByPrefix(ctx, "")
	if err != nil {
		return unknown
	}
	var ids []string
	for _, c := range list {
		if c.Running && (c.Name == "coolify" || strings.HasPrefix(c.Name, "coolify-")) && !docker.LevelrailOwned(c.Labels) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "No leftover Coolify is running on this host."}
	}
	var used uint64
	measured := 0
	if si, ok := runtime.(docker.StatsInspector); ok {
		for _, s := range docker.StatsMany(ctx, si, ids) {
			if s.Err == nil {
				used += s.Stats.MemoryUsageBytes
				measured++
			}
		}
	}
	memory := "its memory use could not be read"
	if measured == len(ids) {
		memory = fmt.Sprintf("using %s of memory", humanfmt.Bytes(int64(used))) //nolint:gosec // bounded by host memory
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message:  fmt.Sprintf("Coolify is still running here (%d containers), %s.", len(ids), memory),
		Fix:      "After every app has moved and is verified, follow the Retire Coolify step of the migration exit report. Nothing is stopped for you.",
		DocsPath: "/migrate-from-coolify",
	}
}
