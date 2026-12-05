package adopt

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func codes(n []Note) []string {
	var out []string
	for _, v := range n {
		out = append(out, v.Code)
	}
	return out
}

func TestAdoptBuild(t *testing.T) {
	port := []docker.HostPort{{ContainerPort: 80, Protocol: "tcp", HostPort: 18000}}
	rep := Build([]docker.HostContainer{
		{Name: "mine", Image: "x:1", ManagedBy: docker.ManagedThisInstance},
		{Name: "web", Image: "nginx", State: "running", Ports: port},
		{Name: "pg", Image: "registry.test:5000/library/postgres:16", State: "running",
			Mounts: []docker.HostMount{{Type: "volume", Name: "pgdata", Target: "/var/lib/postgresql/data"}}},
		{Name: "job", Image: "busybox:1", State: "exited"},
		{Name: "shop-db-1", Image: "redis:7", ComposeProject: "shop", State: "running"},
		{Name: "shop-web-1", Image: "shop-web:1", ComposeProject: "shop", State: "running", Ports: port},
	})
	if rep.Managed != 1 || len(rep.Candidates) != 4 {
		t.Fatalf("managed=%d candidates=%+v", rep.Managed, rep.Candidates)
	}
	by := map[string]Candidate{}
	for _, c := range rep.Candidates {
		by[c.Name] = c
	}
	for name, kind := range map[string]Kind{"web": KindApp, "pg": KindDatabase, "job": KindUnknown, "shop": KindCompose} {
		if by[name].Kind != kind {
			t.Errorf("%s kind = %q, want %q", name, by[name].Kind, kind)
		}
	}
	if got := codes(by["job"].Unknowns); !slices.Contains(got, "no_ports") || len(by["job"].WouldCreate) != 0 {
		t.Errorf("unknown must say why and create nothing: %v", got)
	}
	if got := codes(by["pg"].CannotCarry); !slices.Contains(got, "database_data") || !slices.Contains(got, "named_volume") {
		t.Errorf("pg cannot carry: %v", got)
	}
	if got := codes(by["web"].Risks); !slices.Contains(got, "port_conflict") || !slices.Contains(got, "floating_tag") {
		t.Errorf("web risks: %v", got)
	}
	if len(by["shop"].WouldCreate) != 3 || len(by["shop"].Containers) != 2 {
		t.Errorf("shop: %+v", by["shop"].WouldCreate)
	}
}
