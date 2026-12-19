// Package diskpressure turns free space and the live disk settings into one ladder: ok, warn, preview, block.
package diskpressure

import (
	"context"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Level is how much pressure a filesystem is under, worst last.
type Level string

// Ladder rungs. Warn alerts, preview shows a dry run to confirm, block refuses writes.
const (
	LevelUnknown Level = "unknown"
	LevelOK      Level = "ok"
	LevelWarn    Level = "warn"
	LevelPreview Level = "preview"
	LevelBlock   Level = "block"
)

const mib = int64(1) << 20

// Config holds the rungs. A percent of 0 turns that rung off, so the byte floors alone keep the old behaviour.
type Config struct {
	WarnPct    int
	PreviewPct int
	BlockPct   int
	// WarnFree and BlockFree are byte floors seeded from the older MiB settings.
	WarnFree  int64
	BlockFree int64
}

// IntGetter reads one integer runtime setting.
type IntGetter interface {
	Int(ctx context.Context, key string) int
}

// FromSettings reads the ladder from live settings on every call.
func FromSettings(ctx context.Context, g IntGetter) Config {
	// ref: f382e2cb6f8f
	return Config{
		WarnPct:    g.Int(ctx, runtimesettings.KeyDiskPressureWarnPct),
		PreviewPct: g.Int(ctx, runtimesettings.KeyDiskPressurePreviewPct),
		BlockPct:   g.Int(ctx, runtimesettings.KeyDiskPressureBlockPct),
		WarnFree:   int64(g.Int(ctx, runtimesettings.KeyDiskLowFreeMB)) * mib,
		BlockFree:  int64(g.Int(ctx, runtimesettings.KeyDiskCriticalFreeMB)) * mib,
	}
}

// Rank orders levels; unknown sorts below ok so an unreadable disk never wins.
func Rank(l Level) int {
	switch l {
	case LevelBlock:
		return 4
	case LevelPreview:
		return 3
	case LevelWarn:
		return 2
	case LevelOK:
		return 1
	}
	return 0
}

// Compute returns the worst rung the reading reaches. A total of 0 or less is unknown.
func Compute(free, total int64, c Config) Level {
	if total <= 0 {
		return LevelUnknown
	}
	free = min(max(free, 0), total)
	// Critical above low would make warn unreachable, so the block floor is clamped.
	blockFree := min(c.BlockFree, c.WarnFree)
	used := (total - free) * 100 / total
	switch {
	case free < blockFree, c.BlockPct > 0 && used >= int64(c.BlockPct):
		return LevelBlock
	case c.PreviewPct > 0 && used >= int64(c.PreviewPct):
		return LevelPreview
	case free < c.WarnFree, c.WarnPct > 0 && used >= int64(c.WarnPct):
		return LevelWarn
	}
	return LevelOK
}
