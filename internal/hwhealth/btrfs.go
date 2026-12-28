package hwhealth

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/diskfree"
)

// btrfsMounts returns one mount point per Btrfs device, so subvolumes are not repeated.
func btrfsMounts(mountinfo string) []string {
	// ref: f77308cf6926
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(mountinfo, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		f, g := strings.Fields(before), strings.Fields(after)
		if !ok || len(f) < 5 || len(g) < 2 || g[0] != "btrfs" || seen[g[1]] || !strings.HasPrefix(f[4], "/") {
			continue
		}
		seen[g[1]] = true
		out = append(out, f[4])
	}
	return out
}

func collectBtrfs(ctx context.Context, root string, run poolRunner) []Pool {
	raw, err := os.ReadFile(filepath.Join(root, "proc/self/mountinfo")) // #nosec G304 -- fixed kernel path below the given root
	if err != nil {
		return []Pool{}
	}
	out := []Pool{}
	for _, mount := range btrfsMounts(string(raw)) {
		stats, err := run(ctx, "btrfs", "device", "stats", mount)
		if err != nil {
			continue
		}
		p := Pool{Kind: PoolBtrfs, Name: mount, State: "ok", Errors: parseBtrfsStats(string(stats))}
		if p.Errors > 0 {
			p.State = "errors"
		}
		if info, err := diskfree.Stat(mount); err == nil {
			p.SizeBytes, p.UsedBytes = info.Total, info.Total-info.Free
		}
		if scrub, err := run(ctx, "btrfs", "scrub", "status", mount); err == nil {
			p.Scrub = parseBtrfsScrub(string(scrub))
		}
		out = append(out, p)
	}
	return out
}

func parseBtrfsStats(raw string) (errs int64) {
	for _, line := range strings.Split(raw, "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			errs += n
		}
	}
	return errs
}

func parseBtrfsScrub(raw string) string {
	var parts []string
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && (key == "Status" || key == "Error summary" || key == "Scrub started") {
			parts = append(parts, key+": "+strings.TrimSpace(value))
		}
	}
	return strings.Join(parts, ", ")
}
