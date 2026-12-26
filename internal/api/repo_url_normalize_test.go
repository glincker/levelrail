package api

import "testing"

func TestNormalizePastedRepoURL(t *testing.T) {
	cases := []struct{ in, url, ref, dir string }{
		{"https://github.com/acme/shop", "https://github.com/acme/shop", "", ""},
		{"https://github.com/acme/shop.git/", "https://github.com/acme/shop", "", ""},
		{"git@github.com:acme/shop.git", "https://github.com/acme/shop", "", ""},
		{"ssh://git@gitlab.com/acme/shop.git", "https://gitlab.com/acme/shop", "", ""},
		{"ssh://git@git.example.com:2222/acme/shop.git", "https://git.example.com/acme/shop", "", ""},
		{"git@gitlab.com:group/sub/shop.git", "https://gitlab.com/group/sub/shop", "", ""},
		{"https://github.com/acme/shop/tree/dev/apps/web?tab=1", "https://github.com/acme/shop", "dev", "apps/web"},
		{"https://gitea.example.com/acme/shop#readme", "https://gitea.example.com/acme/shop", "", ""},
		{"https://gitlab.com/group/sub/shop/-/tree/dev/apps/web", "https://gitlab.com/group/sub/shop", "dev", "apps/web"},
		{"https://git.example.com/group/sub/shop/-/blob/dev/README.md", "https://git.example.com/group/sub/shop", "dev", ""},
		{"https://gitlab.com/group/shop/-/merge_requests/4", "https://gitlab.com/group/shop", "", ""},
		{"https://gitea.example.com/acme/shop/src/branch/dev", "https://gitea.example.com/acme/shop", "dev", ""},
		{"https://gitea.example.com/acme/shop/src/branch/dev/apps/web", "https://gitea.example.com/acme/shop", "dev", "apps/web"},
		{"https://github.com/acme/shop/blob/dev/main.go", "https://github.com/acme/shop", "dev", ""},
		{"https://github.com/acme/shop/pull/12/files", "https://github.com/acme/shop", "", ""},
		{"https://github.com/acme/pull", "https://github.com/acme/pull", "", ""},
		{"https://gitlab.com/group/blob", "https://gitlab.com/group/blob", "", ""},
		{"https://bitbucket.org/acme/shop/src/dev/apps/web", "https://bitbucket.org/acme/shop", "dev", "apps/web"},
		{"https://acme@dev.azure.com/acme/Shop/_git/app", "https://dev.azure.com/acme/Shop/_git/app", "", ""},
		{"https://dev.azure.com/acme/Shop/_git/app?path=/apps/web&version=GBdev", "https://dev.azure.com/acme/Shop/_git/app", "dev", "apps/web"},
		{"https://dev.azure.com/acme/Shop/_git/app?path=/README.md", "https://dev.azure.com/acme/Shop/_git/app", "", ""},
	}
	for _, c := range cases {
		u, ref, dir := normalizePastedRepoURL(c.in)
		if u != c.url || ref != c.ref || dir != c.dir {
			t.Errorf("%q = %q %q %q, want %q %q %q", c.in, u, ref, dir, c.url, c.ref, c.dir)
		}
	}
}

func TestRepoUnderInstance(t *testing.T) {
	const org = "https://dev.azure.com/acme"
	cases := []struct {
		repo string
		want bool
	}{
		{"https://dev.azure.com/acme/Shop/_git/app", true},
		{"https://dev.azure.com/Acme/Shop/_git/app", true},
		{"https://dev.azure.com/other/Shop/_git/app", false},
		{"https://dev.azure.com/acme-evil/Shop/_git/app", false},
		{"https://dev.azure.com/acme/../other/_git/app", false},
		{"http://dev.azure.com/acme/Shop/_git/app", false},
		{"https://evil.example/acme/Shop/_git/app", false},
	}
	for _, c := range cases {
		if got := repoUnderInstance(c.repo, org); got != c.want {
			t.Errorf("repoUnderInstance(%q) = %v, want %v", c.repo, got, c.want)
		}
	}
}
