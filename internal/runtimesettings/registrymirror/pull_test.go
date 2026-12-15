package registrymirror

import (
	"context"
	"errors"
	"testing"
)

func TestPullFirstRewritesAndTagsBack(t *testing.T) {
	const ref = "ghcr.io/glincker/levelrail:v1.7.5"
	var pulled, tagged []string
	pull := func(_ context.Context, r string) error {
		pulled = append(pulled, r)
		if r == "docker.io/levelrail/levelrail:v1.7.5" {
			return errors.New("blocked")
		}
		return nil
	}
	tag := func(_ context.Context, src, dst string) error {
		tagged = append(tagged, src+">"+dst)
		return nil
	}
	err := PullFirst(context.Background(), ref, []string{"docker.io/levelrail", "quay.io/glinr"}, pull, tag)
	if err != nil || len(pulled) != 2 || len(tagged) != 1 || tagged[0] != "quay.io/glinr/levelrail:v1.7.5>"+ref {
		t.Fatalf("err %v pulled %v tagged %v", err, pulled, tagged)
	}
	pulled, tagged = nil, nil
	if err := PullFirst(context.Background(), ref, nil, pull, tag); err != nil || len(pulled) != 1 || pulled[0] != ref || len(tagged) != 0 {
		t.Fatalf("no fallbacks: err %v pulled %v tagged %v", err, pulled, tagged)
	}
}
