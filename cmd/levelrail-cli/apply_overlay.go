package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/apiclient"
)

// overlayKey identifies the document an overlay patches.
type overlayKey struct{ kind, name string }

func (k overlayKey) String() string { return k.kind + "/" + k.name }

// applyOverlays patches the base documents with the overlay files, in order.
// It runs on the client only: the server sees ordinary merged documents.
func applyOverlays(files []apiclient.IaCFile, overlays []string) ([]apiclient.IaCFile, error) {
	for _, dir := range overlays {
		entries, err := collectIaCEntries([]string{dir})
		if err != nil {
			return nil, fmt.Errorf("--overlay %s: %w", dir, err)
		}
		patches := map[overlayKey]*yaml.Node{}
		origin := map[overlayKey]string{}
		for _, e := range entries {
			docs, err := decodeYAMLDocs(e.file.Content)
			if err != nil {
				return nil, newValidationError("--overlay %s: %v", e.rel, err)
			}
			for _, d := range docs {
				key, ok := docKey(d)
				if !ok {
					return nil, newValidationError("--overlay %s: every document needs kind and metadata.name", e.rel)
				}
				if prev, dup := origin[key]; dup {
					return nil, newValidationError("--overlay: %s is patched in both %s and %s", key, prev, e.rel)
				}
				patches[key], origin[key] = d, e.rel
			}
		}
		used := map[overlayKey]bool{}
		out := make([]apiclient.IaCFile, len(files))
		for i, f := range files {
			content, err := patchFile(f, patches, used)
			if err != nil {
				return nil, err
			}
			out[i] = apiclient.IaCFile{Name: f.Name, Content: content}
		}
		for key, file := range origin {
			if !used[key] {
				return nil, newValidationError("--overlay %s: %s matches no document in the base files", file, key)
			}
		}
		files = out
	}
	return files, nil
}

func decodeYAMLDocs(content string) ([]*yaml.Node, error) {
	dec := yaml.NewDecoder(strings.NewReader(content))
	var out []*yaml.Node
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if n.Kind == yaml.DocumentNode && len(n.Content) == 1 && n.Content[0].Kind == yaml.MappingNode {
			out = append(out, n.Content[0])
		}
	}
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func docKey(d *yaml.Node) (overlayKey, bool) {
	kind, meta := mapValue(d, "kind"), mapValue(d, "metadata")
	if kind == nil || meta == nil || meta.Kind != yaml.MappingNode {
		return overlayKey{}, false
	}
	name := mapValue(meta, "name")
	if name == nil || kind.Value == "" || name.Value == "" {
		return overlayKey{}, false
	}
	return overlayKey{kind.Value, name.Value}, true
}

// patchFile rewrites only the documents an overlay targets; every other
// document of the file keeps its exact bytes, comments included.
func patchFile(f apiclient.IaCFile, patches map[overlayKey]*yaml.Node, used map[overlayKey]bool) (string, error) {
	parts := splitYAMLDocs(f.Content)
	for i, part := range parts {
		docs, err := decodeYAMLDocs(part)
		if err != nil || len(docs) != 1 {
			continue
		}
		key, ok := docKey(docs[0])
		patch := patches[key]
		if !ok || patch == nil {
			continue
		}
		used[key] = true
		mergeNode(docs[0], patch)
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(docs[0]); err != nil {
			return "", fmt.Errorf("--overlay %s: %w", key, err)
		}
		_ = enc.Close()
		parts[i] = buf.String()
	}
	return strings.Join(parts, "---\n"), nil
}

// splitYAMLDocs splits on separator lines, keeping each part's own text.
func splitYAMLDocs(content string) []string {
	var parts []string
	var cur strings.Builder
	for _, line := range strings.SplitAfter(content, "\n") {
		if strings.TrimRight(line, " \r\n") == "---" {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteString(line)
	}
	return append(parts, cur.String())
}

// mergeNode merges patch into base: maps merge by key, anything else (lists
// and scalars) replaces, and a null in the patch removes the key. Scalars keep
// their original tag, so numbers and booleans stay typed.
func mergeNode(base, patch *yaml.Node) {
	for i := 0; i+1 < len(patch.Content); i += 2 {
		k, pv := patch.Content[i], patch.Content[i+1]
		if k.Value == "kind" || k.Value == "version" {
			continue
		}
		idx := -1
		for j := 0; j+1 < len(base.Content); j += 2 {
			if base.Content[j].Value == k.Value {
				idx = j
				break
			}
		}
		switch {
		case pv.Tag == "!!null":
			if idx >= 0 {
				base.Content = append(base.Content[:idx], base.Content[idx+2:]...)
			}
		case idx < 0:
			base.Content = append(base.Content, k, pv)
		case base.Content[idx+1].Kind == yaml.MappingNode && pv.Kind == yaml.MappingNode:
			mergeNode(base.Content[idx+1], pv)
		default:
			base.Content[idx+1] = pv
		}
	}
}
