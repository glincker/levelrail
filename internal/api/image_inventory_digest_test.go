package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestVerifyDigestRefPrefersOwnRepository(t *testing.T) {
	const sum = "@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	rollback, own := "levelrail-rollback/web"+sum, "ghcr.io/acme/web"+sum
	cases := []struct {
		name string
		rec  docker.ImageRecord
		want string
	}{
		{"rollback first", docker.ImageRecord{Tags: []string{"levelrail-rollback/web:a1", "ghcr.io/acme/web:v1"}, RepoDigests: []string{rollback, own}}, own},
		{"untagged", docker.ImageRecord{RepoDigests: []string{rollback, own}}, own},
		{"only rollback", docker.ImageRecord{Tags: []string{"levelrail-rollback/web:a1"}, RepoDigests: []string{rollback}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := verifyDigestRef(c.rec); got != c.want {
				t.Errorf("verifyDigestRef = %q, want %q", got, c.want)
			}
		})
	}
}
