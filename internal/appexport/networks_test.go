package appexport

import (
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/spec"
)

func TestRenderKeepsNetworks(t *testing.T) {
	networks := []spec.ServiceNetwork{{Name: "lan", Subnet: "172.28.5.0/24", Gateway: "172.28.5.1", IPv4Address: "172.28.5.10", Aliases: []string{"front"}}}
	files, err := Render(Input{AppName: "shop", Services: []Service{
		{Key: "web", Image: "acme/web:1", Runtime: &spec.RuntimeOptions{Networks: networks}},
		{Key: "db", Image: "acme/db:1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name != "docker-compose.yml" {
			continue
		}
		parsed, err := compose.Parse(f.Content)
		if err != nil {
			t.Fatalf("exported file does not parse: %v\n%s", err, f.Content)
		}
		services, _, err := compose.ToDesiredServices("shop", parsed)
		if err != nil {
			t.Fatalf("exported file does not deploy: %v\n%s", err, f.Content)
		}
		for _, s := range services {
			if s.Image == "acme/web:1" && (s.Runtime == nil || !reflect.DeepEqual(s.Runtime.Networks, networks)) {
				t.Errorf("networks did not survive the export:\n%s", f.Content)
			}
		}
		return
	}
	t.Fatal("no docker-compose.yml")
}
