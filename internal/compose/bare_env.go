package compose

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// isBareEnvName reports a name that takes its value from the variables. A bare SERVICE_ name declares a magic var.
func isBareEnvName(key string) bool { return !strings.HasPrefix(key, "SERVICE_") }

// bareEnvNames lists, per service, the environment names written with no value.
func bareEnvNames(data []byte) map[string][]string {
	// ref: 03787be4de5c
	var doc struct {
		Services map[string]map[string]yaml.Node `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := map[string][]string{}
	for name, svc := range doc.Services {
		node, ok := svc["environment"]
		if !ok {
			continue
		}
		var bare []string
		switch resolved := resolveAlias(&node); {
		case resolved == nil:
		case resolved.Kind == yaml.SequenceNode:
			var items []string
			if resolved.Decode(&items) == nil {
				for _, item := range items {
					if !strings.Contains(item, "=") && isBareEnvName(item) {
						bare = append(bare, item)
					}
				}
			}
		case resolved.Kind == yaml.MappingNode:
			var m map[string]*string
			if resolved.Decode(&m) == nil {
				for _, key := range slices.Sorted(maps.Keys(m)) {
					if m[key] == nil && isBareEnvName(key) {
						bare = append(bare, key)
					}
				}
			}
		}
		if len(bare) > 0 {
			out[name] = bare
		}
	}
	return out
}

// fillBareEnv gives each bare name that has a variable the value ${NAME} would.
func (f *File) fillBareEnv(svcKey string, svc *Service) {
	for _, name := range f.bareEnv[svcKey] {
		if _, ok := f.InterpVars[name]; !ok {
			continue
		}
		env := maps.Clone(svc.Environment)
		if env == nil {
			env = Environment{}
		}
		env[name] = "${" + name + "}"
		svc.Environment = env
		// An env_file value of the same name is literal, this one is not.
		delete(f.literalEnv[svcKey], name)
	}
}

func (f *File) bareEnvNotices(service string) []Notice {
	var notices []Notice
	svc := f.Services[service]
	for _, name := range f.bareEnv[service] {
		_, set := svc.Environment[name]
		if _, ok := f.InterpVars[name]; ok || set {
			continue
		}
		notices = append(notices, Notice{Level: NoticeLevelWarning, Service: service, Message: fmt.Sprintf(
			"environment: %s has no value and is not set in the container; write %s=value or add the variable", name, name)})
	}
	return notices
}
