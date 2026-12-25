package deploy

import (
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/spec"
)

// ErrServiceNotBuilt marks a service that a version of the repository does not build as a container.
var ErrServiceNotBuilt = errors.New("the repository does not build this service at that version")

// ServiceBuild returns how DeploySpec would build the one service key of services from the checkout
// at sourceDir, compose files expanded. Only the build is returned: the service keeps its own settings.
func ServiceBuild(services map[string]spec.Service, key, sourceDir string) (spec.Build, error) {
	// ref: faa09ebfa768
	expanded, _, err := expandComposeServices(services, sourceDir)
	if err != nil {
		return spec.Build{}, fmt.Errorf("deploy: service %q: %w", key, err)
	}
	svc, ok := expanded[key]
	if !ok || svc.Build.Type == spec.BuildImage || svc.Build.Type == spec.BuildStatic {
		return spec.Build{}, fmt.Errorf("service %q: %w", key, ErrServiceNotBuilt)
	}
	return svc.Build, nil
}
