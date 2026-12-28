package cleanup

import (
	"slices"
	"testing"
)

func TestRemovableKernelsKeepsRunningAndOnePrevious(t *testing.T) {
	candidates := []string{
		"linux-image-6.8.0-31-generic", "linux-modules-6.8.0-31-generic",
		"linux-image-6.8.0-40-generic", "linux-modules-6.8.0-40-generic",
		"linux-image-6.8.0-45-generic", "linux-image-6.8.0-50-generic", "libfoo1",
	}
	got := removableKernels(candidates, "6.8.0-50-generic")
	want := []string{"linux-image-6.8.0-31-generic", "linux-modules-6.8.0-31-generic", "linux-image-6.8.0-40-generic", "linux-modules-6.8.0-40-generic"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestSimulatedRemovals(t *testing.T) {
	got := simulatedRemovals("Reading package lists...\nPurg linux-image-6.8.0-31-generic [6.8.0]\nRemv libfoo1 [1]\n")
	if !slices.Equal(got, []string{"linux-image-6.8.0-31-generic", "libfoo1"}) {
		t.Fatalf("got %v", got)
	}
}
