package spec

import "fmt"

// maxSidecars keeps one app from fanning out into an unbounded set of companions.
const maxSidecars = 8

// Sidecar is a companion container that starts before the app container and
// stops after it. It mounts the app's volumes and restarts with the app.
type Sidecar struct {
	Name    string            `yaml:"name" json:"name"`
	Image   string            `yaml:"image" json:"image"`
	Command []string          `yaml:"command,omitempty" json:"command,omitempty"`
	Env     map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
}

func (svc *Service) validateSidecars(name string) error {
	// ref: 84ec47d9680d
	if len(svc.Sidecars) == 0 {
		return nil
	}
	if svc.Build.Type == "static" || svc.Build.Type == "compose" {
		return fmt.Errorf("spec: service %q: sidecars need a single container build, not %s", name, svc.Build.Type)
	}
	if len(svc.Sidecars) > maxSidecars {
		return fmt.Errorf("spec: service %q: sidecars has at most %d entries", name, maxSidecars)
	}
	seen := map[string]bool{}
	for i, sc := range svc.Sidecars {
		switch {
		case sc.Name == "" || !nameLike.MatchString(sc.Name):
			return fmt.Errorf("spec: service %q: sidecars[%d].name must be a lowercase name", name, i)
		case seen[sc.Name]:
			return fmt.Errorf("spec: service %q: sidecar name %q is used twice", name, sc.Name)
		case sc.Image == "":
			return fmt.Errorf("spec: service %q: sidecar %q needs an image", name, sc.Name)
		}
		seen[sc.Name] = true
	}
	return nil
}
