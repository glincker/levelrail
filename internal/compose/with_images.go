package compose

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// WithImages returns the compose file with each service named in images running that image and
// building nothing. A name the file does not have is an error, so a typo never deploys silently.
func WithImages(data []byte, images map[string]string) ([]byte, error) {
	// ref: e3f625a28c95
	// Extends first: a build inherited from another service would come back otherwise.
	resolved, err := resolveExtends(data)
	if err != nil {
		return nil, err
	}
	var probe map[string]any
	var doc yaml.Node
	if yaml.Unmarshal(resolved, &probe) != nil || yaml.Unmarshal(resolved, &doc) != nil || len(doc.Content) == 0 {
		return nil, errors.New("compose: the file is not valid YAML")
	}
	budget := maxRepoNodes
	top, err := expandNode(doc.Content[0], &budget, 0)
	if err != nil {
		return nil, err
	}
	services := mapGet(top, "services")
	var unknown []string
	for _, name := range sortedMapKeys(images) {
		svc := mapGet(services, name)
		if svc == nil || svc.Kind != yaml.MappingNode {
			unknown = append(unknown, name)
			continue
		}
		mapDelete(svc, "build")
		mapSet(svc, "image", quotedNode(images[name]))
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("the compose file has no service named %s", strings.Join(unknown, ", "))
	}
	out, err := yaml.Marshal(top)
	if err != nil {
		return nil, fmt.Errorf("compose: rewrite: %w", err)
	}
	return out, nil
}
