package api

import "testing"

func TestSSHOwnerRepo(t *testing.T) {
	cases := []struct {
		url, owner, repo string
		ok               bool
	}{
		{"git@github.com:acme/web.git", "acme", "web", true},
		{"ssh://git@github.com/acme/web", "acme", "web", true},
		{"https://github.com/acme/web.git", "", "", false},
		{"git@github.com:acme/a/b.git", "", "", false},
	}
	for _, c := range cases {
		o, r, ok := sshOwnerRepo(c.url)
		if ok != c.ok || o != c.owner || r != c.repo {
			t.Errorf("%s: got %q %q %v", c.url, o, r, ok)
		}
	}
}
