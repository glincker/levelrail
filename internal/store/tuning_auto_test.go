package store

import "testing"

func TestTuningWithHostDefaults(t *testing.T) {
	unset := func(string) string { return "" }
	off := func(string) string { return "0" }
	const gb = int64(1) << 30
	tests := []struct {
		name        string
		in          Tuning
		total       int64
		env         func(string) string
		cache, mmap int
	}{
		{"unknown memory keeps defaults", Tuning{}, 0, unset, 0, 0},
		{"small host keeps defaults", Tuning{}, gb / 2, unset, 0, 0},
		{"8 GB host", Tuning{}, 8 * gb, unset, 32, 256},
		{"large host is capped", Tuning{}, 64 * gb, unset, 64, 256},
		{"explicit settings win", Tuning{CacheSizeMB: 8, MmapSizeMB: 16}, 8 * gb, unset, 8, 16},
		{"percent 0 turns auto off", Tuning{}, 8 * gb, off, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in.withHostDefaults(tt.total, 5, tt.env)
			if got.CacheSizeMB != tt.cache || got.MmapSizeMB != tt.mmap {
				t.Fatalf("cache %d mmap %d, want %d and %d", got.CacheSizeMB, got.MmapSizeMB, tt.cache, tt.mmap)
			}
		})
	}
}
