package docker

import "testing"

func TestRepoDigestForSkipsOtherRepositories(t *testing.T) {
	const sum = "@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	digests := []string{"levelrail-rollback/api1" + sum, "nginx" + sum}
	if got := RepoDigestFor("docker.io/library/nginx:1.27", digests); got != "nginx"+sum {
		t.Fatalf("own repo digest = %q", got)
	}
	if got := RepoDigestFor("levelrail/web:abc", digests); got != "" {
		t.Fatalf("another repository's digest was returned: %q", got)
	}
}
