package adopt

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type fakeHost struct {
	hosts    []docker.HostContainer
	restarts map[string]int
	mutated  int
}

func (f *fakeHost) List(context.Context) ([]docker.HostContainer, error) { return f.hosts, nil }
func (f *fakeHost) StartStamp(_ context.Context, id string) (string, error) {
	return strings.Repeat("s", 1+f.restarts[id]), nil
}

type fakeStore struct{ got []Record }

func (s *fakeStore) Put(_ context.Context, r Record) error { s.got = append(s.got, r); return nil }

func TestAdoptInPlaceThreeStacks(t *testing.T) {
	mk := func(proj string, port int) docker.HostContainer {
		return docker.HostContainer{
			ID: "id-" + proj, Name: proj + "-web-1", Image: "nginx:1.27", State: "running",
			ComposeProject: proj, ComposeService: "web", RestartPolicy: "unless-stopped",
			Ports:  []docker.HostPort{{ContainerPort: 80, Protocol: "tcp", HostPort: port}},
			Mounts: []docker.HostMount{{Type: "volume", Name: proj + "_data", Target: "/data"}},
		}
	}
	h := &fakeHost{hosts: []docker.HostContainer{mk("a", 18001), mk("b", 18002), mk("c", 18003)}, restarts: map[string]int{}}
	st := &fakeStore{}
	plan := PlanInPlace(Build(h.hosts))
	if len(plan.Records) != 3 || len(st.got) != 0 {
		t.Fatalf("dry run must plan 3 and store nothing: %d %d", len(plan.Records), len(st.got))
	}
	res, err := ApplyInPlace(context.Background(), h, st, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.got) != 3 || res.Restarts != 0 || !res.PortsIdentical || !res.VolumesIdentical {
		t.Fatalf("bad result: %+v stored=%d", res, len(st.got))
	}
	files, err := MoveBack(st.got[0])
	if err != nil {
		t.Fatal(err)
	}
	var compose string
	for _, f := range files {
		if f.Name == "docker-compose.yml" {
			compose = string(f.Content)
		}
	}
	if !strings.Contains(compose, "18001") || !strings.Contains(compose, "a_data") {
		t.Fatalf("export lost port or volume:\n%s", compose)
	}
}
