package diagnose

import (
	"slices"
	"testing"
)

func TestListenAndLimitCauses(t *testing.T) {
	loop := logs("Uvicorn running on http://127.0.0.1:8000\nreadiness probe: connection refused")
	heap := logs("FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory")
	tests := []struct {
		name    string
		in      Input
		want    string
		kind    string
		exclude string
	}{
		{"loopback", Input{Facts: Facts{Port: 8000}, RecentLogLines: loop}, CauseLoopbackOnly, FixPatch, CauseHealthcheckFail},
		{"loopback with HOST set", Input{Facts: Facts{Port: 8000, EnvKeys: []string{"HOST"}}, RecentLogLines: loop}, CauseLoopbackOnly, FixManual, CauseHealthcheckFail},
		{"node heap", Input{Facts: Facts{MemoryBytes: 1024 * mib}, RecentLogLines: heap}, CauseNodeHeapLimit, FixPatch, CauseOOMKilled},
		{"node heap without limit", Input{RecentLogLines: heap}, CauseNodeHeapLimit, FixInput, CauseOOMKilled},
		{"file watchers", Input{RecentLogLines: logs("Error: ENOSPC: System limit for number of file watchers reached, watch '/app'")}, CauseFileWatchLimit, FixManual, CauseBuildOutOfDisk},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(tc.in)
			got := codes(causes)
			i := slices.Index(got, tc.want)
			if i < 0 || slices.Contains(got, tc.exclude) {
				t.Fatalf("causes %v, want %s without %s", got, tc.want, tc.exclude)
			}
			if kind := causes[i].Fixes[0].Kind; kind != tc.kind {
				t.Fatalf("fix kind %s, want %s", kind, tc.kind)
			}
		})
	}
}

func TestLoopbackIgnoredWhenBoundToAllAddresses(t *testing.T) {
	in := Input{Facts: Facts{Port: 5000}, RecentLogLines: logs("* Running on all addresses (0.0.0.0)\n* Running on http://127.0.0.1:5000\nreadiness probe failed")}
	if slices.Contains(codes(Analyze(in)), CauseLoopbackOnly) {
		t.Fatal("a server on every address is not loopback only")
	}
}
