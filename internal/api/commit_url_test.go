package api

import "testing"

func TestCommitURL(t *testing.T) {
	const sha = "0123abc"
	tests := []struct {
		name, kind, remote, sha, want string
	}{
		{"github https", forgeGitHub, "https://github.com/o/r.git", sha, "https://github.com/o/r/commit/0123abc"},
		{"credentials stripped", forgeGitHub, "https://user:secret@github.com/o/r?token=x#f", sha, "https://github.com/o/r/commit/0123abc"},
		{"scp form", forgeGitHub, "git@github.com:o/r.git", sha, "https://github.com/o/r/commit/0123abc"},
		{"ssh port dropped", forgeGitea, "ssh://git@git.test:2222/o/r", sha, "https://git.test/o/r/commit/0123abc"},
		{"gitlab subgroup", forgeGitLab, "https://gl.test/g/s/p.git", sha, "https://gl.test/g/s/p/-/commit/0123abc"},
		{"bitbucket", forgeBitbucket, "https://bitbucket.org/w/r", sha, "https://bitbucket.org/w/r/commits/0123abc"},
		{"http keeps port", forgeGitea, "http://git.test:3000/o/r", sha, "http://git.test:3000/o/r/commit/0123abc"},
		{"unknown forge", "", "https://git.test/o/r", sha, ""},
		{"not a sha", forgeGitHub, "https://github.com/o/r", "main/../x", ""},
		{"script scheme", forgeGitHub, "javascript://github.com/o/r", sha, ""},
		{"file path", forgeGitHub, "/srv/repos/o/r", sha, ""},
		{"no repo path", forgeGitHub, "https://github.com/o", sha, ""},
	}
	for _, tt := range tests {
		if got := commitURL(tt.kind, tt.remote, tt.sha); got != tt.want {
			t.Errorf("%s: commitURL = %q, want %q", tt.name, got, tt.want)
		}
	}
}
