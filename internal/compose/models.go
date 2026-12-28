package compose

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// ModelUse is one service's reference to an entry of the top-level models:.
type ModelUse struct {
	Service string
	Key     string
	// Ref is models.<key>.model, empty when the key is not declared.
	Ref string
	// EndpointVar and ModelVar are the long form's variable names, empty when unset.
	EndpointVar string
	ModelVar    string
	// Ignored lists models.<key> settings that change nothing here.
	Ignored []string
}

type modelBinding struct {
	EndpointVar string `yaml:"endpoint_var"`
	ModelVar    string `yaml:"model_var"`
}

// parseModelUses reads services.*.models in short (list) and long (map) form,
// ordered by service then key.
func parseModelUses(data []byte) ([]ModelUse, error) {
	// ref: e8506fce5602
	var doc struct {
		Models   map[string]yaml.Node `yaml:"models"`
		Services map[string]struct {
			Models yaml.Node `yaml:"models"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("compose: models: %w", err)
	}
	refs := map[string]string{}
	ignored := map[string][]string{}
	for key, node := range doc.Models {
		var m struct {
			Model string `yaml:"model"`
		}
		if err := node.Decode(&m); err != nil {
			return nil, fmt.Errorf("compose: models.%s: %w", key, err)
		}
		refs[key] = m.Model
		var set map[string]any
		if err := node.Decode(&set); err != nil {
			return nil, fmt.Errorf("compose: models.%s: %w", key, err)
		}
		for _, k := range []string{"context_size", "runtime_flags"} {
			if _, ok := set[k]; ok {
				ignored[key] = append(ignored[key], k)
			}
		}
	}
	var out []ModelUse
	for _, service := range slices.Sorted(maps.Keys(doc.Services)) {
		node := doc.Services[service].Models
		bindings := map[string]modelBinding{}
		switch node.Kind {
		case 0:
			continue
		case yaml.SequenceNode:
			var keys []string
			if err := node.Decode(&keys); err != nil {
				return nil, fmt.Errorf("compose: service %q: models: %w", service, err)
			}
			for _, k := range keys {
				bindings[k] = modelBinding{}
			}
		case yaml.MappingNode:
			if err := node.Decode(&bindings); err != nil {
				return nil, fmt.Errorf("compose: service %q: models: %w", service, err)
			}
		default:
			return nil, fmt.Errorf("compose: service %q: models: must be a list or a map", service)
		}
		for _, key := range slices.Sorted(maps.Keys(bindings)) {
			b := bindings[key]
			out = append(out, ModelUse{Service: service, Key: key, Ref: refs[key], EndpointVar: b.EndpointVar, ModelVar: b.ModelVar, Ignored: ignored[key]})
		}
	}
	return out, nil
}
