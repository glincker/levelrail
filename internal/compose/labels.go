package compose

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Labels is labels:, read from the map form or the list of "key=value" strings.
type Labels map[string]string

// UnmarshalYAML implements the map-or-list union.
func (l *Labels) UnmarshalYAML(node *yaml.Node) error {
	// ref: cf3ca35a3436
	switch node.Kind {
	case yaml.MappingNode:
		var m map[string]string
		if err := node.Decode(&m); err != nil {
			return fmt.Errorf("labels: %w", err)
		}
		*l = m
		return nil
	case yaml.SequenceNode:
		var items []string
		if err := node.Decode(&items); err != nil {
			return fmt.Errorf("labels: %w", err)
		}
		m := make(map[string]string, len(items))
		for _, item := range items {
			key, value, _ := strings.Cut(item, "=")
			m[key] = value
		}
		*l = m
		return nil
	default:
		return fmt.Errorf("labels: must be a mapping or a list of key=value strings")
	}
}
