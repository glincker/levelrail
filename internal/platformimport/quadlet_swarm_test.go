package platformimport

import (
	"os"
	"strings"
	"testing"
)

func TestQuadletAndSwarmImport(t *testing.T) {
	read := func(p string) []byte {
		b, err := os.ReadFile(p) //nolint:gosec // fixed testdata paths
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	in, err := ParseQuadletUnits([]QuadletUnit{
		{Name: "web.container", Data: read("testdata/quadlet/web.container")},
		{Name: "worker.service", Data: read("testdata/quadlet/worker.service")},
	}, "quadlet")
	if err != nil || len(in.Apps) != 2 {
		t.Fatalf("quadlet = %+v, %v", in, err)
	}
	web, worker := in.Apps[0], in.Apps[1]
	if web.Image != "ghcr.io/example/web:1.2" || web.Port != 3000 || len(web.Secrets) != 1 || web.Secrets[0].Name != "API_TOKEN" {
		t.Errorf("web = %+v", web)
	}
	if worker.Image != "ghcr.io/example/worker:2" || worker.Port != 9000 || worker.Name != "worker" {
		t.Errorf("worker = %+v", worker)
	}
	for _, a := range in.Apps {
		for _, s := range a.Secrets {
			if strings.Contains(s.Hint, "abc") {
				t.Error("value leaked into hint")
			}
		}
	}
	sw, err := SwarmStackToEmit(read("testdata/swarm/stack.yml"), "swarm")
	if err != nil || len(sw.Apps) != 1 {
		t.Fatalf("swarm = %+v, %v", sw, err)
	}
	api := sw.Apps[0]
	if api.Replicas != 3 || api.Port != 3000 || api.Memory != "512M" || api.NanoCPUs != 5e8 || len(api.Notes) != 2 {
		t.Errorf("api = %+v", api)
	}
	for _, s := range api.Secrets {
		if strings.Contains(s.Hint, "hunter2") {
			t.Error("value leaked into hint")
		}
	}
}
