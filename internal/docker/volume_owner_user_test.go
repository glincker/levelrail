package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/docker/docker/api/types/container"
)

// A nil engine client proves the root spec user short-circuits before any image inspect.
func TestChownFreshVolumes_SpecRootUserSkipsImageLookup(t *testing.T) {
	c := &Client{}
	vols := []VolumeMount{{Name: "data", ContainerPath: "/data"}}
	for _, u := range []string{"root", "0", "0:0"} {
		if err := c.chownFreshVolumes(context.Background(), "cid", "img:1", u, vols); err != nil {
			t.Fatalf("chownFreshVolumes(user %q) error = %v", u, err)
		}
	}
}

func TestResolveImageUser_RejectsOutOfRangeIDs(t *testing.T) {
	c := &Client{}
	for _, u := range []string{"-1", "2147483648", "99999999999", "1000:-5", "1000:2147483648", "1000:0"} {
		if _, _, err := c.resolveImageUser(context.Background(), "cid", u); err == nil {
			t.Errorf("resolveImageUser(%q) accepted an out of range id", u)
		}
	}
	if uid, gid, err := c.resolveImageUser(context.Background(), "cid", "2147483647:1"); err != nil || uid != 2147483647 || gid != 1 {
		t.Errorf("resolveImageUser(max) = %d,%d,%v", uid, gid, err)
	}
}

func TestSharedAmong(t *testing.T) {
	self := containerWho{app: "a", user: "1000:1000"}
	old := containerWho{app: "a", user: "0:0"}
	other := containerWho{app: "b", user: "1000:1000"}
	ids := map[string]containerWho{"old": old, "sib": old, "oth": other}
	lookup := func(id string) (containerWho, error) {
		if id == "bad" {
			return containerWho{}, errors.New("gone")
		}
		return ids[id], nil
	}
	tests := []struct {
		name string
		list []container.Summary
		want bool
	}{
		{"stopped old container with other user", []container.Summary{{ID: "old", State: "exited"}}, false},
		{"running sibling with other user", []container.Summary{{ID: "sib", State: "running"}}, true},
		{"other app running", []container.Summary{{ID: "oth", State: "running"}}, true},
		{"other app stopped", []container.Summary{{ID: "oth", State: "exited"}}, false},
		{"self only", []container.Summary{{ID: "me", State: "running"}}, false},
		{"lookup error on running", []container.Summary{{ID: "bad", State: "running"}}, true},
	}
	for _, tt := range tests {
		if got := sharedAmong(tt.list, "me", self, lookup); got != tt.want {
			t.Errorf("%s: sharedAmong = %v, want %v", tt.name, got, tt.want)
		}
	}
}
