package compose

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ignoredBuildKeys only tune caching or metadata, so dropping them builds the same app.
var ignoredBuildKeys = map[string]bool{
	"cache_from": true, "cache_to": true, "no_cache": true, "pull": true, "labels": true, "tags": true,
	"platforms": true, "shm_size": true, "ulimits": true, "provenance": true, "sbom": true, "isolation": true,
}

// build records a service's build: block and points the service at the image it will produce.
func (r *repoResolver) build(name string, svc *yaml.Node) error {
	// ref: 7da2db3a973e
	raw := mapGet(svc, "build")
	if raw == nil {
		return nil
	}
	b := RepoBuild{Service: name, Platform: mapString(svc, "platform")}
	context := "."
	switch raw.Kind {
	case yaml.ScalarNode:
		context = raw.Value
	case yaml.MappingNode:
		for i := 0; i+1 < len(raw.Content); i += 2 {
			key, val := raw.Content[i].Value, raw.Content[i+1]
			var err error
			switch {
			case key == "context":
				context = val.Value
			case key == "dockerfile":
				b.Dockerfile, err = r.buildValue(val.Value)
			case key == "target":
				b.Target, err = r.buildValue(val.Value)
			case key == "args":
				b.Args, err = r.buildArgs(val)
			case ignoredBuildKeys[key]:
				r.notes = append(r.notes, fmt.Sprintf("service %q: build.%s is ignored", name, key))
			case strings.HasPrefix(key, "x-"):
			default:
				// Refused, not ignored: these include privileged, ssh, secrets and extra contexts.
				err = errors.New("not supported")
			}
			if err != nil {
				return fmt.Errorf("build.%s: %w", key, err)
			}
		}
	default:
		return errors.New("build: must be a path or a mapping")
	}
	context, err := r.buildValue(context)
	if err != nil {
		return fmt.Errorf("build.context: %w", err)
	}
	if strings.Contains(context, "://") || strings.HasPrefix(context, "git@") {
		return errors.New("build.context: must be a directory in the repository, not a URL")
	}
	if b.ContextDir, err = r.files.rel(context); err != nil {
		return fmt.Errorf("build.context: %w", err)
	}
	if filepath.IsAbs(b.Dockerfile) || !filepath.IsLocal(filepath.Join(b.ContextDir, b.Dockerfile)) {
		return fmt.Errorf("build.dockerfile: %w", errRepoPath)
	}
	r.builds = append(r.builds, b)
	mapDelete(svc, "build")
	// The image exists only on this server, so a forced registry pull would always fail.
	mapDelete(svc, "pull_policy")
	mapSet(svc, "image", quotedNode(r.src.ImageFor(name)))
	r.changed = true
	return nil
}

// buildValue expands app variables. An unset one is an error here, because a
// half-expanded value would build something the author did not ask for.
func (r *repoResolver) buildValue(s string) (string, error) {
	for _, name := range VarRefs(s) {
		if r.src.Withheld[name] {
			return "", withheldError(name)
		}
	}
	unset := false
	out, err := interpolateValue(s, r.src.Vars, func(string) { unset = true })
	if err != nil {
		return "", err
	}
	if unset {
		return "", errors.New("uses a variable that is not set on the app and has no default")
	}
	if strings.Contains(out, "${SERVICE_") {
		return "", errors.New("generated SERVICE_ values cannot be used in a build, they would stay in the image")
	}
	return unescapeDollar(out), nil
}

func withheldError(name string) error {
	return fmt.Errorf("%s holds a stored value that needs the read:sensitive ability, send the value again to use it in a build", name)
}

func (r *repoResolver) buildArgs(raw *yaml.Node) (map[string]string, error) {
	out := map[string]string{}
	add := func(key, val string, hasVal bool) error {
		if key == "" {
			return errors.New("an argument has no name")
		}
		if !hasVal {
			// Compose reads a bare name from the caller's environment; here that is the app's variables.
			if r.src.Withheld[key] {
				return withheldError(key)
			}
			if v, ok := r.src.Vars[key]; ok {
				out[key] = v
			}
			return nil
		}
		v, err := r.buildValue(val)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		out[key] = v
		return nil
	}
	switch {
	case raw.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(raw.Content); i += 2 {
			val := raw.Content[i+1]
			if err := add(raw.Content[i].Value, val.Value, val.Tag != "!!null"); err != nil {
				return nil, err
			}
		}
	case raw.Kind == yaml.SequenceNode:
		for _, it := range raw.Content {
			k, v, has := strings.Cut(it.Value, "=")
			if err := add(k, v, has); err != nil {
				return nil, err
			}
		}
	case raw.Tag != "!!null":
		return nil, errors.New("must be a mapping or a list")
	}
	return out, nil
}
