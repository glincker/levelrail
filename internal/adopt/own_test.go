package adopt

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestFindOwn(t *testing.T) {
	mount := func(src string) []docker.HostMount {
		return []docker.HostMount{{Type: "bind", Source: src, Target: src}}
	}
	hosts := []docker.HostContainer{
		{ID: "aaa1", ComposeProject: "levelrail", NetworkMode: "host", Mounts: mount("/var/run/docker.sock")},
		{ID: "aaa2", ComposeProject: "levelrail"},
		{ID: "bbb1", Mounts: mount("/var/run/")},
		{ID: "ccc1", ComposeProject: "blog", Mounts: mount("/volume1/run")},
	}
	for name, tc := range map[string]struct {
		self docker.Self
		want map[string]error
	}{
		"known":            {docker.Self{ID: "aaa1", InContainer: true}, map[string]error{"aaa1": ErrOwnStack, "aaa2": ErrOwnStack}},
		"unknown":          {docker.Self{InContainer: true}, map[string]error{"aaa1": ErrMaybeOwnStack, "aaa2": ErrMaybeOwnStack, "bbb1": ErrMaybeOwnStack}},
		"known but absent": {docker.Self{ID: "fff", InContainer: true}, map[string]error{"aaa1": ErrMaybeOwnStack, "aaa2": ErrMaybeOwnStack, "bbb1": ErrMaybeOwnStack}},
		"on the host":      {docker.Self{}, nil},
	} {
		own := FindOwn(hosts, tc.self)
		for _, h := range hosts {
			if !errors.Is(own[h.ID], tc.want[h.ID]) || (tc.want[h.ID] == nil && own[h.ID] != nil) {
				t.Errorf("%s: %s = %v, want %v", name, h.ID, own[h.ID], tc.want[h.ID])
			}
		}
	}
}
