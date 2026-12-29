package appexport

import (
	"strings"
	"testing"
)

func TestRenderKeepsReadOnlyVolumesCompletedDepsAndWarnings(t *testing.T) {
	files, err := Render(Input{AppName: "shop", Services: []Service{
		{Key: "migrate", Image: "acme/m:1", Restart: "no"},
		{
			Key: "web", Image: "acme/web:1",
			Volumes:            []Volume{{Name: "shop-web-data", ContainerPath: "/data", ReadOnly: true}},
			DependsOn:          []string{"migrate"},
			DependsOnCompleted: []string{"migrate"},
			Unsupported:        []string{"sidecar containers are not written"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var compose string
	for _, f := range files {
		if f.Name == "docker-compose.yml" {
			compose = string(f.Content)
		}
	}
	for _, want := range []string{
		`"shop_web_data:/data:ro"`,
		"condition: service_completed_successfully",
		"#   - web: sidecar containers are not written",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose is missing %q:\n%s", want, compose)
		}
	}
}
