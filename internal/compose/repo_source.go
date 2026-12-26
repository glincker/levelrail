package compose

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
)

// RepoBuild is one service's build: block, with ContextDir relative to the
// checkout root and Dockerfile relative to ContextDir.
type RepoBuild struct {
	Service    string
	ContextDir string
	Dockerfile string
	Target     string
	Platform   string
	Args       map[string]string
}

// RepoSource says where a compose file sits in a git checkout and how its
// built services are named.
type RepoSource struct {
	Root        string
	ComposePath string
	// Vars are the app variables build: fields may reference.
	Vars map[string]string
	// Withheld are app variables left out of Vars; a build: field naming one is refused, never defaulted.
	Withheld map[string]bool
	// Profiles are the enabled ones; a service behind any other profile is not built.
	Profiles []string
	// ImageFor names the image a built service runs.
	ImageFor func(service string) string
}

// RepoInline is repository content copied into the compose file for one service.
// Service is empty for a config no service uses.
type RepoInline struct {
	Service string
	Files   map[string]string
	Env     map[string]string
}

// RepoCompose is a compose file that no longer needs its checkout.
type RepoCompose struct {
	Body   []byte
	Builds []RepoBuild
	// Inlined lists the copied content in service order, for a secret scan.
	Inlined []RepoInline
	// Notes name what was skipped, never a value.
	Notes []string
}

// ResolveRepo inlines the checkout files a compose file refers to and swaps each
// build: for the image it will produce, so the result deploys, rolls back and
// replays like a pasted file. A file that uses none of this comes back unchanged.
func ResolveRepo(data []byte, src RepoSource) (RepoCompose, error) {
	// ref: b9857d0c4dcc
	resolved, err := resolveExtends(data)
	if err != nil {
		return RepoCompose{}, err
	}
	// The decoder's own alias limits run first. A syntax error is left for the parser to report.
	var probe map[string]any
	var doc yaml.Node
	if yaml.Unmarshal(resolved, &probe) != nil || yaml.Unmarshal(resolved, &doc) != nil || len(doc.Content) == 0 {
		return RepoCompose{Body: data}, nil
	}
	budget := maxRepoNodes
	top, err := expandNode(doc.Content[0], &budget, 0)
	if err != nil {
		return RepoCompose{}, err
	}
	services := mapGet(top, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return RepoCompose{Body: data}, nil
	}
	files, err := newRepoFiles(src.Root, filepath.Dir(filepath.FromSlash(src.ComposePath)))
	if err != nil {
		return RepoCompose{}, err
	}
	defer files.close()
	r := &repoResolver{src: src, top: top, files: files, configs: map[string]repoFile{}, used: map[string]bool{}}
	if err := r.topConfigs(); err != nil {
		return RepoCompose{}, err
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, svc := services.Content[i].Value, services.Content[i+1]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		if err := r.service(name, svc); err != nil {
			return RepoCompose{}, fmt.Errorf("service %q: %w", name, err)
		}
	}
	r.inlineUnused()
	if !r.changed {
		return RepoCompose{Body: data, Notes: r.notes}, nil
	}
	out, err := yaml.Marshal(top)
	if err != nil {
		return RepoCompose{}, fmt.Errorf("compose: rewrite: %w", err)
	}
	f, err := Parse(out)
	if err != nil {
		return RepoCompose{}, err
	}
	for _, name := range sortedServiceNames(f) {
		if err := spec.ValidateFiles(f.Services[name].Files, spec.FileLimitsFromEnv()); err != nil {
			return RepoCompose{}, fmt.Errorf("service %q: %w", name, err)
		}
	}
	return RepoCompose{Body: out, Builds: r.builds, Inlined: r.inlined, Notes: r.notes}, nil
}

type repoResolver struct {
	src      RepoSource
	top      *yaml.Node
	files    *repoFiles
	builds   []RepoBuild
	notes    []string
	inlined  []RepoInline
	configs  map[string]repoFile // top-level configs read from the repository
	used     map[string]bool
	envBytes int64
	changed  bool
}

func (r *repoResolver) service(name string, svc *yaml.Node) error {
	in := RepoInline{Service: name, Files: map[string]string{}}
	r.configFiles(svc, in.Files)
	var err error
	if in.Env, err = r.envFile(name, svc); err != nil {
		return err
	}
	if err := r.volumes(svc, in.Files); err != nil {
		return err
	}
	if len(in.Files) > 0 || len(in.Env) > 0 {
		r.inlined = append(r.inlined, in)
	}
	// A service behind a profile that is off never starts, so it is not built either.
	if p := mapGet(svc, "profiles"); p != nil && len(p.Content) > 0 &&
		!slices.ContainsFunc(p.Content, func(n *yaml.Node) bool { return slices.Contains(r.src.Profiles, n.Value) }) {
		return nil
	}
	return r.build(name, svc)
}

// configFiles adds the repository files behind the service's configs: references.
func (r *repoResolver) configFiles(svc *yaml.Node, files map[string]string) {
	refs := mapGet(svc, "configs")
	if refs == nil {
		return
	}
	for _, ref := range refs.Content {
		name := ref.Value
		if ref.Kind == yaml.MappingNode {
			name = mapString(ref, "source")
		}
		if f, ok := r.configs[name]; ok {
			r.used[name] = true
			files[f.path] = f.content
		}
	}
}

// inlineUnused lists configs no service uses: they are still saved with the revision.
func (r *repoResolver) inlineUnused() {
	files := map[string]string{}
	for name, f := range r.configs {
		if !r.used[name] {
			files[f.path] = f.content
		}
	}
	if len(files) > 0 {
		r.inlined = append(r.inlined, RepoInline{Files: files})
	}
}

// topConfigs inlines top-level configs: entries that name a repository file.
func (r *repoResolver) topConfigs() error {
	configs := mapGet(r.top, "configs")
	if configs == nil || configs.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(configs.Content); i += 2 {
		name, cfg := configs.Content[i].Value, configs.Content[i+1]
		file := mapGet(cfg, "file")
		if file == nil || mapGet(cfg, "content") != nil {
			continue
		}
		got, err := r.files.read(file.Value)
		if err != nil {
			return fmt.Errorf("configs %q: file %q: %w", name, file.Value, err)
		}
		r.configs[name] = got
		mapDelete(cfg, "file")
		mapSet(cfg, "content", quotedNode(got.content))
		r.changed = true
	}
	return nil
}

// envFile merges env_file: under environment:, which wins. A missing file is
// noted, not fatal: env files are usually left out of git and set on the app.
// It returns the values it read.
func (r *repoResolver) envFile(name string, svc *yaml.Node) (map[string]string, error) {
	raw := mapGet(svc, "env_file")
	if raw == nil {
		return nil, nil
	}
	refs, err := envFileRefs(raw)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{}
	for _, ref := range refs {
		got, err := readEnvFile(r.src.Root, r.files.dir, ref)
		if errors.Is(err, errEnvFileUnavailable) || errors.Is(err, fs.ErrNotExist) {
			r.notes = append(r.notes, fmt.Sprintf("service %q: env_file %q is not in the repository, skipped; set its variables on the app", name, ref.Path))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("env_file %q: %w", ref.Path, err)
		}
		for k, v := range got {
			vals[k] = v
		}
	}
	for k, v := range vals {
		r.envBytes += int64(len(k) + len(v))
	}
	if limit := maxEnvFileBytes(); r.envBytes > limit {
		return nil, fmt.Errorf("env_file values of all services are over the %d byte limit (%s)", limit, envMaxEnvFileBytes)
	}
	if err := mergeEnvNode(svc, vals); err != nil {
		return nil, err
	}
	mapDelete(svc, "env_file")
	r.changed = true
	return vals, nil
}

func envFileRefs(raw *yaml.Node) ([]EnvFileRef, error) {
	items := []*yaml.Node{raw}
	if raw.Kind == yaml.SequenceNode {
		items = raw.Content
	}
	refs := make([]EnvFileRef, 0, len(items))
	for _, it := range items {
		switch it.Kind {
		case yaml.ScalarNode:
			refs = append(refs, EnvFileRef{Path: it.Value, Required: true})
		case yaml.MappingNode:
			refs = append(refs, EnvFileRef{Path: mapString(it, "path"), Required: mapString(it, "required") != "false"})
		default:
			return nil, errors.New("env_file: entries must be a path or {path, required}")
		}
	}
	return refs, nil
}

func mergeEnvNode(svc *yaml.Node, vals map[string]string) error {
	env := mapGet(svc, "environment")
	if env == nil || env.Tag == "!!null" {
		env = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	set := map[string]bool{}
	switch env.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(env.Content); i += 2 {
			set[env.Content[i].Value] = true
		}
	case yaml.SequenceNode:
		for _, it := range env.Content {
			k, _, _ := strings.Cut(it.Value, "=")
			set[k] = true
		}
	default:
		return errors.New("environment: must be a mapping or a list")
	}
	for _, k := range sortedMapKeys(vals) {
		if set[k] {
			continue
		}
		// Env file values are literal, and environment: is interpolated later.
		v := strings.ReplaceAll(vals[k], "$", "$$")
		if env.Kind == yaml.SequenceNode {
			env.Content = append(env.Content, quotedNode(k+"="+v))
			continue
		}
		env.Content = append(env.Content, quotedNode(k), quotedNode(v))
	}
	if len(env.Content) > 0 {
		mapSet(svc, "environment", env)
	}
	return nil
}

// volumes turns each relative single-file bind mount into an inline config, a
// copy inside the container, so no host path is ever mounted.
func (r *repoResolver) volumes(svc *yaml.Node, files map[string]string) error {
	vols := mapGet(svc, "volumes")
	if vols == nil || vols.Kind != yaml.SequenceNode {
		return nil
	}
	kept := make([]*yaml.Node, 0, len(vols.Content))
	for _, v := range vols.Content {
		source, target, ok := repoMount(v)
		if !ok {
			kept = append(kept, v)
			continue
		}
		got, err := r.files.read(source)
		if err != nil {
			return fmt.Errorf("volumes: %q: %w", source, err)
		}
		files[got.path] = got.content
		if err := r.addConfig(svc, got, target); err != nil {
			return err
		}
	}
	if len(kept) == len(vols.Content) {
		return nil
	}
	r.changed = true
	vols.Content = kept
	if len(kept) == 0 {
		mapDelete(svc, "volumes")
	}
	return nil
}

// repoMount reads a volume entry whose source is a path relative to the compose file.
func repoMount(v *yaml.Node) (source, target string, ok bool) {
	switch v.Kind {
	case yaml.ScalarNode:
		parts := strings.SplitN(v.Value, ":", 3)
		if len(parts) < 2 || !strings.HasPrefix(parts[0], ".") {
			return "", "", false
		}
		return parts[0], parts[1], true
	case yaml.MappingNode:
		source = mapString(v, "source")
		if mapString(v, "type") != "bind" || source == "" || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") {
			return "", "", false
		}
		return source, mapString(v, "target"), true
	}
	return "", "", false
}

func (r *repoResolver) addConfig(svc *yaml.Node, file repoFile, target string) error {
	if err := spec.ValidateFilePath(target); err != nil {
		return fmt.Errorf("volumes: %w", err)
	}
	configs := mapGet(r.top, "configs")
	if configs == nil || configs.Kind != yaml.MappingNode {
		configs = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapSet(r.top, "configs", configs)
	}
	if mapGet(configs, file.configName) == nil {
		cfg := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapSet(cfg, "content", quotedNode(file.content))
		mapSet(configs, file.configName, cfg)
	}
	refs := mapGet(svc, "configs")
	if refs == nil || refs.Kind != yaml.SequenceNode {
		refs = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		mapSet(svc, "configs", refs)
	}
	ref := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	mapSet(ref, "source", quotedNode(file.configName))
	mapSet(ref, "target", quotedNode(target))
	if file.executable {
		mapSet(ref, "mode", quotedNode("0755"))
	}
	refs.Content = append(refs.Content, ref)
	return nil
}
