package iac

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

func specString(d *Document, key string) string {
	if n := mapValue(d.SpecNode, key); n != nil {
		return n.Value
	}
	return ""
}

// FilterProject keeps the documents that belong to one project: the project
// itself, its environments, apps and databases, the domains, load balancers,
// pipelines and alert rules of those apps, and the tags those apps use.
func FilterProject(docs []*Document, project string) []*Document {
	apps := map[string]bool{}
	tags := map[string]bool{}
	for _, d := range docs {
		if d.Kind == KindApp && specString(d, "project") == project {
			apps[d.Name] = true
			if t := mapValue(d.SpecNode, "tags"); t != nil && t.Kind == yaml.SequenceNode {
				for _, n := range t.Content {
					tags[n.Value] = true
				}
			}
		}
	}
	var out []*Document
	for _, d := range docs {
		keep := false
		switch d.Kind {
		case KindProject:
			keep = d.Name == project
		case KindEnvironment, KindDatabase, KindApp, KindNotificationChannel:
			keep = specString(d, "project") == project
		case KindDomain, KindPipeline, KindAlertRule, KindCronJob:
			keep = apps[specString(d, "app")]
		case KindLoadBalancer:
			keep = apps[d.Name]
		case KindTag:
			keep = tags[d.Name]
		case KindCloudAccount, KindCloudNetwork, KindCloudInstance, KindCloudBucket:
			// Cloud documents name an account, not a project; the project stack owns them.
			keep = true
		}
		if keep {
			out = append(out, d)
		}
	}
	return out
}

// AssignProject gives every App and Database document that names no project the given one,
// except those skip reports. A nil skip assigns all of them.
func AssignProject(data []byte, project string, skip func(Kind, string) bool) ([]byte, bool, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	changed := false
	for {
		var root yaml.Node
		if err := dec.Decode(&root); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, false, fmt.Errorf("parse documents: %w", err)
		}
		if len(root.Content) == 1 && setProject(root.Content[0], project, skip) {
			changed = true
		}
		if err := enc.Encode(&root); err != nil {
			return nil, false, fmt.Errorf("render documents: %w", err)
		}
	}
	if !changed {
		return data, false, nil
	}
	if err := enc.Close(); err != nil {
		return nil, false, fmt.Errorf("render documents: %w", err)
	}
	return out.Bytes(), true, nil
}

func setProject(doc *yaml.Node, project string, skip func(Kind, string) bool) bool {
	kind := mapValue(doc, "kind")
	if kind == nil || (Kind(kind.Value) != KindApp && Kind(kind.Value) != KindDatabase) {
		return false
	}
	spec := mapValue(doc, "spec")
	if spec == nil || spec.Kind != yaml.MappingNode || specString(&Document{SpecNode: spec}, "project") != "" {
		return false
	}
	if skip != nil && skip(Kind(kind.Value), documentName(doc)) {
		return false
	}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: project}
	if have := mapValue(spec, "project"); have != nil {
		*have = *value
		return true
	}
	spec.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "project"}, value}, spec.Content...)
	return true
}

func documentName(doc *yaml.Node) string {
	meta := mapValue(doc, "metadata")
	if meta == nil || meta.Kind != yaml.MappingNode {
		return ""
	}
	name := mapValue(meta, "name")
	if name == nil {
		return ""
	}
	return name.Value
}

// ProjectDocument renders a Project document with no settings of its own.
func ProjectDocument(name string) ([]byte, error) {
	out, err := yaml.Marshal(outDoc{Version: SchemaVersion, Kind: KindProject, Metadata: outMeta{Name: name}})
	if err != nil {
		return nil, fmt.Errorf("render project document: %w", err)
	}
	return out, nil
}
