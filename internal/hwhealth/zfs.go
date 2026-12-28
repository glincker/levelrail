package hwhealth

import (
	"context"
	"strconv"
	"strings"
)

func collectZFS(ctx context.Context, run poolRunner) []Pool {
	// ref: 2b85c4528833
	raw, err := run(ctx, "zpool", "list", "-H", "-p", "-o", "name,size,alloc,health")
	if err != nil {
		return []Pool{}
	}
	out := parseZpoolList(string(raw))
	for i := range out {
		status, err := run(ctx, "zpool", "status", "-p", out[i].Name)
		if err != nil {
			continue
		}
		out[i].Errors, out[i].Scrub = parseZpoolStatus(string(status))
	}
	return out
}

func parseZpoolList(raw string) []Pool {
	out := []Pool{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		// A pool name starting with a dash could be read as a flag later.
		if len(f) != 4 || strings.HasPrefix(f[0], "-") {
			continue
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		used, _ := strconv.ParseInt(f[2], 10, 64)
		out = append(out, Pool{Kind: PoolZFS, Name: f[0], SizeBytes: size, UsedBytes: used, State: f[3]})
	}
	return out
}

// parseZpoolStatus sums the READ, WRITE and CKSUM columns and returns the scan line.
func parseZpoolStatus(raw string) (errs int64, scrub string) {
	inConfig := false
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "scan:"):
			scrub = strings.TrimSpace(strings.TrimPrefix(trimmed, "scan:"))
		case strings.HasPrefix(trimmed, "NAME"):
			inConfig = true
		case strings.HasPrefix(trimmed, "errors:"):
			inConfig = false
		case inConfig:
			if f := strings.Fields(trimmed); len(f) >= 5 {
				for _, v := range f[2:5] {
					n, _ := strconv.ParseInt(v, 10, 64)
					errs += n
				}
			}
		}
	}
	return errs, scrub
}
