package api

import (
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// A clone that kept the source's subnet or address could never start next to it.
func TestClone_DropsFixedNetworkAddressing(t *testing.T) {
	source := func() store.DesiredService {
		return store.DesiredService{Name: "web", Image: "i:1", Runtime: &spec.RuntimeOptions{Networks: []spec.ServiceNetwork{
			{Name: "back", Subnet: "172.28.0.0/24", Gateway: "172.28.0.1", IPv4Address: "172.28.0.10", Aliases: []string{"api"}},
			{Name: "front"},
		}}}
	}
	want := []spec.ServiceNetwork{{Name: "back", Aliases: []string{"api"}}, {Name: "front"}}
	clones := map[string]func(store.DesiredService) store.DesiredService{
		"app and environment clone": func(s store.DesiredService) store.DesiredService {
			return cloneDesiredService(s, "copy", nil)
		},
		"project clone": func(s store.DesiredService) store.DesiredService {
			_, out := cloneService(s, nil, map[string]string{"web": "copy"}, projectCloneInclude{Settings: true}, "x", &projectClonePlan{})
			return out
		},
	}
	for name, clone := range clones {
		t.Run(name, func(t *testing.T) {
			src := source()
			got := clone(src)
			if got.Runtime == nil || !reflect.DeepEqual(got.Runtime.Networks, want) {
				t.Errorf("clone runtime = %+v, want networks %+v", got.Runtime, want)
			}
			if !reflect.DeepEqual(src.Runtime, source().Runtime) {
				t.Errorf("source was changed: %+v", src.Runtime.Networks)
			}
		})
	}
}
