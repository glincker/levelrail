package envsettings

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDiffGroupsEachField(t *testing.T) {
	host := 8080
	a := Side{Processes: []string{"worker"}, App: store.DesiredService{
		Port: 3000, Replicas: 1, Strategy: "rolling", Domains: []string{"s.example.com"},
		Env:       map[string]string{"ONLY_A": "value-one", "BOTH": "value-two"},
		Resources: &store.ServiceResources{MemoryBytes: 1 << 30},
		Health:    &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/up"}},
		Volumes:   []store.ServiceVolume{{Name: "d", ContainerPath: "/data"}},
		Labels:    map[string]string{"team": "value-three"},
	}}
	b := Side{Protected: true, App: store.DesiredService{
		Port: 4000, Replicas: 3, Strategy: "recreate", HostPort: &host,
		Env:       map[string]string{"BOTH": "value-four"},
		Resources: &store.ServiceResources{MemoryBytes: 1 << 28},
	}}
	got := Diff(a, b)
	want := map[string]string{
		"health": GroupLook, "memory": GroupLook, "port": GroupLook, "volumes": GroupLook,
		"processes": GroupLook, "env_keys": GroupLook, "strategy": GroupExpected,
		"replicas": GroupExpected, "domains": GroupExpected, "labels": GroupExpected, "host_port": GroupExpected,
	}
	if len(got) != len(want) {
		t.Fatalf("items = %+v", got)
	}
	for _, it := range got {
		if want[it.Field] != it.Group {
			t.Errorf("%s group = %q, want %q", it.Field, it.Group, want[it.Field])
		}
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"value-one", "value-two", "value-three", "value-four"} {
		if strings.Contains(string(raw), value) {
			t.Errorf("a value leaked: %s", raw)
		}
	}
}

func TestDiffMemoryAndSameApps(t *testing.T) {
	small := store.DesiredService{Resources: &store.ServiceResources{MemoryBytes: 1}}
	big := store.DesiredService{Resources: &store.ServiceResources{MemoryBytes: 2}}
	got := Diff(Side{App: small}, Side{App: big, Protected: true})
	if len(got) != 1 || got[0].Group != GroupExpected {
		t.Fatalf("more memory in the protected side = %+v", got)
	}
	if got := Diff(Side{App: big}, Side{App: big}); len(got) != 0 {
		t.Fatalf("same apps = %+v", got)
	}
}
