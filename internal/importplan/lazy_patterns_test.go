package importplan

import (
	"regexp"
	"testing"
)

// A lazy pattern panics on first use, so compile every one here.
func TestLazyPatternsCompile(_ *testing.T) {
	_ = []*regexp.Regexp{
		imageRefRe(),
		scpGitRe(),
		dockerfileR(),
		composeR(),
		repoHostRe(),
		nonSlugRe(),
		varRefRe(),
	}
}
