package application

import (
	"context"
	"testing"
)

type volumeRemoverRuntime struct {
	*fakeRuntime
	withVolumes int
}

func (v *volumeRemoverRuntime) RemoveWithVolumes(ctx context.Context, id string, force bool) error {
	v.withVolumes++
	return v.Remove(ctx, id, force)
}

func TestRemoveContainer_AnonymousVolumesFollowSetting(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   func(context.Context) bool
		want int
	}{
		{"on", func(context.Context) bool { return true }, 1},
		{"off", func(context.Context) bool { return false }, 0},
		{"unset", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &volumeRemoverRuntime{fakeRuntime: newFakeRuntime(0)}
			target := ContainerName("web", "img:v1", "")
			rt.seed(target, true)
			id := rt.containers[target].ID
			c := New("web", &fakeStore{}, rt, WithRemoveAnonymousVolumes(tc.on))
			if err := c.removeContainer(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			if rt.withVolumes != tc.want {
				t.Errorf("RemoveWithVolumes calls = %d, want %d", rt.withVolumes, tc.want)
			}
			if len(rt.names()) != 0 {
				t.Errorf("container still present: %v", rt.names())
			}
		})
	}
}
