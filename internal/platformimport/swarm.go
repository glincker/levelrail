package platformimport

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type swarmFile struct {
	Services map[string]swarmService `yaml:"services"`
	Secrets  map[string]yaml.Node    `yaml:"secrets"`
	Configs  map[string]yaml.Node    `yaml:"configs"`
}

type swarmService struct {
	Image       string    `yaml:"image"`
	Ports       []any     `yaml:"ports"`
	Environment yaml.Node `yaml:"environment"`
	Command     yaml.Node `yaml:"command"`
	Secrets     []any     `yaml:"secrets"`
	Configs     []any     `yaml:"configs"`
	Deploy      struct {
		Mode      string `yaml:"mode"`
		Replicas  int    `yaml:"replicas"`
		Placement struct {
			Constraints []string `yaml:"constraints"`
		} `yaml:"placement"`
		Resources struct {
			Limits struct {
				Memory string  `yaml:"memory"`
				CPUs   float64 `yaml:"cpus"`
			} `yaml:"limits"`
		} `yaml:"resources"`
		UpdateConfig  yaml.Node `yaml:"update_config"`
		RollbackCfg   yaml.Node `yaml:"rollback_config"`
		RestartPolicy yaml.Node `yaml:"restart_policy"`
		Labels        yaml.Node `yaml:"labels"`
	} `yaml:"deploy"`
}

// SwarmStackToEmit reports a Docker Swarm stack file as apps. Swarm only
// keys (placement, update and rollback config, secrets, configs, global
// mode) are listed in the notes because the target has no field for them.
func SwarmStackToEmit(data []byte, source string) (EmitInput, error) {
	// ref: d9af71bf7390
	in := EmitInput{Source: source}
	var f swarmFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return in, fmt.Errorf("stack file does not parse: %w", err)
	}
	names := make([]string, 0, len(f.Services))
	for n := range f.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := f.Services[n]
		if s.Image == "" {
			in.Notes = append(in.Notes, fmt.Sprintf("service %s has no image, skipped: build and push an image, then add an App", n))
			continue
		}
		app := EmitApp{Name: SanitizeName(n), Image: s.Image, PortlessOK: true, Replicas: s.Deploy.Replicas}
		if len(s.Ports) > 0 {
			app.Port = swarmPort(s.Ports[0])
		}
		if len(s.Ports) > 1 {
			app.Notes = append(app.Notes, "extra published ports have no App field, add them by hand")
		}
		for _, k := range envKeys(s.Environment) {
			app.Secrets = append(app.Secrets, EmitSecret{Name: k, Hint: "environment of service " + n + ", value not read"})
		}
		app.Memory = s.Deploy.Resources.Limits.Memory
		if c := s.Deploy.Resources.Limits.CPUs; c > 0 {
			app.NanoCPUs = int64(c * 1e9)
		}
		if s.Deploy.Mode == "global" {
			app.Notes = append(app.Notes, "deploy.mode global runs one task per node, set replicas to the node count by hand")
		}
		if len(s.Deploy.Placement.Constraints) > 0 {
			app.Notes = append(app.Notes, "placement constraints have no equivalent, review them: "+strings.Join(s.Deploy.Placement.Constraints, "; "))
		}
		for key, node := range map[string]yaml.Node{"update_config": s.Deploy.UpdateConfig, "rollback_config": s.Deploy.RollbackCfg, "restart_policy": s.Deploy.RestartPolicy, "labels": s.Deploy.Labels} {
			if node.Kind != 0 {
				app.Notes = append(app.Notes, "deploy."+key+" is Swarm only, review the rollout policy by hand")
			}
		}
		for _, sec := range s.Secrets {
			app.Secrets = append(app.Secrets, EmitSecret{Name: SanitizeName(swarmRefName(sec)), Hint: "Swarm secret of service " + n + ", value not read"})
		}
		if len(s.Configs) > 0 {
			app.Notes = append(app.Notes, "Swarm configs are not carried over, copy their content into files or env")
		}
		sort.Strings(app.Notes)
		in.Apps = append(in.Apps, app)
	}
	if len(f.Secrets) > 0 || len(f.Configs) > 0 {
		in.Notes = append(in.Notes, fmt.Sprintf("stack defines %d secrets and %d configs, none are read", len(f.Secrets), len(f.Configs)))
	}
	if len(in.Apps) == 0 {
		return in, fmt.Errorf("no image based service to emit:\n  %s", strings.Join(in.Notes, "\n  "))
	}
	return in, nil
}

func swarmPort(p any) int {
	switch v := p.(type) {
	case int:
		return v
	case string:
		return publishContainerPort(v)
	case map[string]any:
		if t, ok := v["target"].(int); ok {
			return t
		}
	}
	return 0
}

func swarmRefName(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case map[string]any:
		if n, ok := s["source"].(string); ok {
			return n
		}
	}
	return "secret"
}

// envKeys returns the names of a map or list form environment, never values.
func envKeys(n yaml.Node) []string {
	var keys []string
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			keys = append(keys, n.Content[i].Value)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			k, _, _ := strings.Cut(c.Value, "=")
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}
