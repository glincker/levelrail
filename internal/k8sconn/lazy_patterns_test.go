package k8sconn

import (
	"regexp"
	"testing"
)

// A lazy pattern panics on first use, so compile every one here.
func TestLazyPatternsCompile(_ *testing.T) {
	_ = []*regexp.Regexp{
		eksRegionRe(),
		eksClusterRe(),
		eksKeyIDRe(),
		registryHostRe(),
	}
}
