package dashboards

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultImportMaxBytes is the import size cap when no runtime setting is wired.
const DefaultImportMaxBytes = 256 << 10

// looksLikeJSON sniffs the first non-space byte, so a file needs no extension or content type.
func looksLikeJSON(raw []byte) bool {
	t := bytes.TrimLeft(raw, " \t\r\n\xef\xbb\xbf")
	return len(t) > 0 && t[0] == '{'
}

// yamlToJSON turns a YAML document into JSON for the shared schema check. Anchors, aliases, merge keys,
// explicit tags and duplicate keys are rejected so a small file cannot expand into a large one.
func yamlToJSON(raw []byte) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("%w: not valid YAML or JSON: %s", ErrInvalid, firstLine(err.Error()))
	}
	if root.Kind == 0 || len(root.Content) == 0 {
		return nil, fmt.Errorf("%w: document is empty", ErrInvalid)
	}
	v, err := nodeValue(root.Content[0], "document")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return out, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func nodeValue(n *yaml.Node, path string) (any, error) {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return nil, fmt.Errorf("%s: anchors and aliases are not allowed", path)
	}
	if n.Style&yaml.TaggedStyle != 0 {
		return nil, fmt.Errorf("%s: custom tags are not allowed", path)
	}
	switch n.Kind {
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
				return nil, fmt.Errorf("%s: keys must be plain strings", path)
			}
			if _, dup := m[k.Value]; dup {
				return nil, fmt.Errorf("%s: duplicate key %q", path, k.Value)
			}
			v, err := nodeValue(n.Content[i+1], path+"."+k.Value)
			if err != nil {
				return nil, err
			}
			m[k.Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, 0, len(n.Content))
		for i, c := range n.Content {
			v, err := nodeValue(c, fmt.Sprintf("%s.%d", path, i))
			if err != nil {
				return nil, err
			}
			s = append(s, v)
		}
		return s, nil
	case yaml.ScalarNode:
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if _, isMap := v.(map[string]any); isMap {
			return nil, fmt.Errorf("%s: unsupported value", path)
		}
		return v, nil
	default:
		return nil, fmt.Errorf("%s: unsupported YAML node", path)
	}
}

// MarshalYAML renders a document with a stable key order and a header naming the schema version.
func MarshalYAML(d Doc) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Levelrail dashboard, schema version %d\n", Version)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, fmt.Errorf("dashboards: encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("dashboards: encode yaml: %w", err)
	}
	return buf.Bytes(), nil
}
