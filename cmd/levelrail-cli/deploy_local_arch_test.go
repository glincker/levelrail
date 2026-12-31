package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestForeignPlatforms(t *testing.T) {
	for platform, want := range map[string][]string{
		"linux/arm64":             nil,
		"linux/amd64":             {"linux/amd64"},
		"linux/arm64,linux/amd64": {"linux/amd64"},
		"":                        nil,
	} {
		if got := foreignPlatforms(platform, "arm64"); !slices.Equal(got, want) {
			t.Errorf("%q: %v", platform, got)
		}
	}
}

func TestOutputTailExplains(t *testing.T) {
	var tail outputTail
	cause := errors.New("exit status 1")
	if got := tail.explain(cause); got.Error() != cause.Error() {
		t.Fatalf("changed: %v", got)
	}
	_, _ = tail.Write([]byte(strings.Repeat("x", outputTailBytes) + "standard_init: exec format error\n"))
	if got := tail.explain(cause); !errors.Is(got, cause) || !strings.Contains(got.Error(), "another processor") {
		t.Fatalf("%v", got)
	}
}
