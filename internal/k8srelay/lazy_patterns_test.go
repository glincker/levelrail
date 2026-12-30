package k8srelay

import (
	"regexp"
	"testing"
)

// A lazy pattern panics on first use, so compile every one here.
func TestLazyPatternsCompile(_ *testing.T) {
	_ = []*regexp.Regexp{
		reImageDigest(),
		reManifestToken(),
		reDNSLabel(),
		reName(),
		reResource(),
		reGroup(),
		reVersion(),
	}
}
