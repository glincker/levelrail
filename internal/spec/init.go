package spec

import (
	"fmt"
	"time"
)

// maxInitContainers keeps a start from chaining an unbounded list of steps.
const maxInitContainers = 8

// InitContainer is one step run to completion before the app container starts.
// An empty Image runs the service's own image, the usual shape for a migration.
type InitContainer struct {
	Name    string            `yaml:"name" json:"name"`
	Image   string            `yaml:"image,omitempty" json:"image,omitempty"`
	Command []string          `yaml:"command" json:"command"`
	Env     map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	// Timeout is a Go duration; empty uses the deploys.init_timeout_seconds setting.
	Timeout string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

func (svc *Service) validateInit(name string) error {
	if len(svc.Init) == 0 {
		return nil
	}
	if svc.Build.Type == "static" || svc.Build.Type == "compose" {
		return fmt.Errorf("spec: service %q: init needs a single container build, not %s", name, svc.Build.Type)
	}
	if len(svc.Init) > maxInitContainers {
		return fmt.Errorf("spec: service %q: init has at most %d entries", name, maxInitContainers)
	}
	seen := map[string]bool{}
	for i, ic := range svc.Init {
		switch {
		case ic.Name == "" || !nameLike.MatchString(ic.Name):
			return fmt.Errorf("spec: service %q: init[%d].name must be a lowercase name", name, i)
		case seen[ic.Name]:
			return fmt.Errorf("spec: service %q: init name %q is used twice", name, ic.Name)
		case len(ic.Command) == 0:
			return fmt.Errorf("spec: service %q: init %q needs a command", name, ic.Name)
		}
		seen[ic.Name] = true
		if ic.Timeout != "" {
			if d, err := time.ParseDuration(ic.Timeout); err != nil || d <= 0 {
				return fmt.Errorf("spec: service %q: init %q timeout %q is not a positive duration", name, ic.Name, ic.Timeout)
			}
		}
	}
	return nil
}
