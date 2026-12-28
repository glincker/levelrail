package catalog

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// Fields of a binding that carry a credential and are therefore set through secrets.
const (
	BindingFieldPassword = "password"
	BindingFieldURL      = "url"
)

// BindExisting drops the bundled database and writes values(field) into the variables it used to feed.
func (b DatabaseBinding) BindExisting(body []byte, values func(field string) (string, bool)) ([]byte, error) {
	// ref: ee278319c065
	stripped, err := b.Strip(body, true)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(stripped, &doc); err != nil {
		return nil, fmt.Errorf("catalog: existing database: parse compose: %w", err)
	}
	services := mappingValue(doc.Content[0], "services")
	for _, name := range slices.Sorted(maps.Keys(b.Env)) {
		svc := mappingValue(services, name)
		if svc == nil {
			return nil, fmt.Errorf("catalog: existing database: no %q service", name)
		}
		env := mappingValue(svc, "environment")
		if env == nil {
			env = &yaml.Node{Kind: yaml.MappingNode}
			svc.Content = append(svc.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "environment"}, env)
		}
		for _, v := range slices.Sorted(maps.Keys(b.Env[name])) {
			value, ok := values(b.Env[name][v])
			if !ok {
				return nil, fmt.Errorf("catalog: existing database: field %q is not supported", b.Env[name][v])
			}
			if env.Kind == yaml.SequenceNode {
				env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v + "=" + value})
				continue
			}
			env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: v}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
		}
	}
	return yaml.Marshal(&doc)
}
