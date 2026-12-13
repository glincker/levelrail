package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/gitsshkey"
)

func TestGitAccessRepoURLAcceptsSSHForms(t *testing.T) {
	for _, u := range []string{"ssh://git@example.com/o/r.git", "git@example.com:o/r.git", "deploy@example.com:o/r.git", "https://example.com/o/r.git"} {
		if err := validateGitAccessRepoURL(u); err != nil {
			t.Errorf("%q rejected: %v", u, err)
		}
	}
	if err := validateGitAccessRepoURL("ftp://example.com/o/r"); err == nil {
		t.Error("ftp accepted")
	}
}

func TestGitSSHUserFromURL(t *testing.T) {
	cases := map[string]string{
		"ssh://deploy@example.com/o/r.git": "deploy",
		"bot@example.com:o/r.git":          "bot",
		"ssh://example.com/o/r.git":        "git",
		"git@example.com:o/r.git":          "git",
	}
	for in, want := range cases {
		if got := gitsshkey.User(in); got != want {
			t.Errorf("User(%q) = %q, want %q", in, got, want)
		}
	}
}
