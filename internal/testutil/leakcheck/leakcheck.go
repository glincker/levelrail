// Package leakcheck fails a test that leaves a goroutine blocked forever.
package leakcheck

import (
	"bytes"
	"runtime/pprof"
	"testing"
)

// Check fails t if it ends with more leaked goroutines than it started with. Call it
// first, so it runs after the other cleanups. Only unreachable blocking is detected.
func Check(t testing.TB) {
	// ref: f17aeaf168a1
	t.Helper()
	before, _ := Leaked()
	t.Cleanup(func() {
		if after, stacks := Leaked(); after > before {
			t.Errorf("leaked %d goroutine(s):\n%s", after-before, stacks)
		}
	})
}

// Leaked runs leak detection and returns the process-wide count with their stacks.
func Leaked() (int, string) {
	p := pprof.Lookup("goroutineleak")
	if p == nil {
		return 0, ""
	}
	var buf bytes.Buffer
	if err := p.WriteTo(&buf, 1); err != nil {
		return 0, ""
	}
	return p.Count(), buf.String()
}
