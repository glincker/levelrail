package deploy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestServiceBuildPicksOneServiceOfTheRepository(t *testing.T) {
	dir := t.TempDir()
	compose := "services:\n  worker:\n    build:\n      context: ./worker\n  cache:\n    image: redis:7\n"
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	services := map[string]spec.Service{
		"api":   {Build: spec.Build{Type: spec.BuildDockerfile, Path: "api/Dockerfile", BaseDirectory: "api"}},
		"docs":  {Build: spec.Build{Type: spec.BuildStatic, Path: "docs"}},
		"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}},
	}
	for key, wantDir := range map[string]string{"api": "api", "worker": "worker"} {
		got, err := ServiceBuild(services, key, dir)
		if err != nil || got.Type != spec.BuildDockerfile || got.BaseDirectory != wantDir {
			t.Errorf("%s = %+v, %v; want a Dockerfile build in %s", key, got, err, wantDir)
		}
	}
	for _, key := range []string{"docs", "cache", "stack", "gone"} {
		if _, err := ServiceBuild(services, key, dir); !errors.Is(err, ErrServiceNotBuilt) {
			t.Errorf("%s: err = %v, want ErrServiceNotBuilt", key, err)
		}
	}
}
