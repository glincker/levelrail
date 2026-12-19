package diskpressure

import "testing"

const mib = int64(1) << 20

func TestComputeLadder(t *testing.T) {
	const total = 1000 * mib
	c := Config{WarnPct: 80, PreviewPct: 90, BlockPct: 97, WarnFree: 100 * mib, BlockFree: 50 * mib}
	tests := []struct {
		name string
		free int64
		cfg  Config
		want Level
	}{
		{"plenty", 500 * mib, c, LevelOK},
		{"warn by pct", 190 * mib, c, LevelWarn},
		{"preview by pct", 90 * mib, Config{PreviewPct: 90}, LevelPreview},
		{"block by pct", 20 * mib, Config{BlockPct: 97}, LevelBlock},
		{"warn by floor only", 80 * mib, Config{WarnFree: 100 * mib, BlockFree: 50 * mib}, LevelWarn},
		{"block by floor only", 10 * mib, Config{WarnFree: 100 * mib, BlockFree: 50 * mib}, LevelBlock},
		{"block floor above warn clamps to warn floor", 80 * mib, Config{WarnFree: 100 * mib, BlockFree: 500 * mib}, LevelBlock},
		{"unknown total", 10, c, LevelUnknown},
	}
	for _, tc := range tests {
		total := int64(total)
		if tc.want == LevelUnknown {
			total = 0
		}
		if got := Compute(tc.free, total, tc.cfg); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
}
