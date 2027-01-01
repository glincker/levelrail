package adopt

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envsensitive"
	"github.com/glincker/levelrail/internal/spec"
)

const maxYAMLNodes = 20000

// FolderProject is the preview of moving one compose project in. It holds env
// names only, never values.
type FolderProject struct {
	Name     string          `json:"name"`
	AppName  string          `json:"app_name"`
	Path     string          `json:"path"`
	File     string          `json:"compose_file"`
	Services []FolderService `json:"services"`
	Volumes  []FolderVolume  `json:"volumes"`
	Env      []EnvName       `json:"env"`
	Warnings []Note          `json:"warnings"`
	Blockers []Note          `json:"blockers"`
	// Running marks a source stack that still has running containers.
	Running bool `json:"running"`
}

// FolderService is one compose service.
type FolderService struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// FolderVolume is one piece of data: a named volume that gets copied, or a host
// directory that keeps being used where it is.
type FolderVolume struct {
	Service string `json:"service"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Dest    string `json:"dest,omitempty"`
	Target  string `json:"target"`
	// Missing marks a source volume that Docker does not have.
	Missing bool `json:"missing,omitempty"`
}

// Volume kinds in a FolderVolume.
const (
	VolumeCopy  = "copy"
	VolumeReuse = "reuse"
)

// PreparedProject is what applying needs. Body and InterpEnv never leave the server.
type PreparedProject struct {
	Report    FolderProject
	Body      []byte
	InterpEnv map[string]string
}

type projectBuild struct {
	root, dir string
	lim       FolderLimits
	report    FolderProject
	dotenv    map[string]string
	fileEnv   map[string]string
	values    []string
}

func (b *projectBuild) warn(code, subject, msg string) {
	// ref: e5e1a6dbffd8
	b.report.Warnings = append(b.report.Warnings, Note{Code: code, Subject: subject, Message: b.scrub(msg)})
}

func (b *projectBuild) block(code, subject, msg string) {
	b.report.Blockers = append(b.report.Blockers, Note{Code: code, Subject: subject, Message: b.scrub(msg)})
}

// scrub removes env values from text that came out of a parser or validator.
func (b *projectBuild) scrub(msg string) string {
	for _, v := range b.values {
		if len(v) >= 4 {
			msg = strings.ReplaceAll(msg, v, "***")
		}
	}
	return msg
}

// PrepareFolderProject re-reads the project at path under root, for applying.
// appName overrides the name derived from the project.
func PrepareFolderProject(root, path, appName string, lim FolderLimits) (PreparedProject, error) {
	resolved, err := resolveRoot(root)
	if err != nil {
		return PreparedProject{}, err
	}
	dir, err := filepath.EvalSymlinks(path)
	if err != nil || !within(resolved, dir) {
		return PreparedProject{}, refuse("the project is not inside the scanned folder")
	}
	entries, _ := readDirBounded(dir, lim.MaxEntries)
	file := composeFileIn(entries)
	if file == "" {
		return PreparedProject{}, refuse("no compose file in that folder")
	}
	return prepareProject(resolved, dir, file, appName, lim), nil
}

func prepareProject(root, dir, file, appName string, lim FolderLimits) PreparedProject {
	b := &projectBuild{root: root, dir: dir, lim: lim, fileEnv: map[string]string{}, dotenv: map[string]string{}}
	b.report = FolderProject{Path: dir, File: file, Services: []FolderService{}, Volumes: []FolderVolume{}, Env: []EnvName{}, Warnings: []Note{}, Blockers: []Note{}}
	body := b.build(file, appName)
	return PreparedProject{Report: b.report, Body: body, InterpEnv: b.allVars()}
}

func (b *projectBuild) setNames(declared, appName string) {
	name := declared
	if name == "" {
		name = b.dotenv["COMPOSE_PROJECT_NAME"]
	}
	if name == "" {
		name = filepath.Base(b.dir)
	}
	b.report.Name = sanitizeProject(name)
	if appName == "" {
		appName = strings.Trim(strings.ReplaceAll(b.report.Name, "_", "-"), "-")
	}
	b.report.AppName = appName
}

var projectChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// sanitizeProject matches how compose derives a project name from a folder.
func sanitizeProject(s string) string {
	return strings.TrimLeft(projectChars.ReplaceAllString(strings.ToLower(s), ""), "_-")
}

func (b *projectBuild) loadDotenv() {
	data, err := readInside(b.root, filepath.Join(b.dir, ".env"), b.lim.MaxFileBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		b.block("env_unreadable", ".env", readProblem(err, ".env"))
		return
	}
	vars, err := compose.ParseDotenv(string(data))
	if err != nil {
		b.block("env_invalid", ".env", err.Error())
		return
	}
	b.dotenv = vars
	for _, v := range vars {
		b.values = append(b.values, v)
	}
}

func readProblem(err error, name string) string {
	if errors.Is(err, ErrFolderRefused) {
		return err.Error()
	}
	return name + " cannot be read"
}

var overrideFileNames = []string{"compose.override.yaml", "compose.override.yml", "docker-compose.override.yaml", "docker-compose.override.yml"}

func (b *projectBuild) build(file, appName string) []byte {
	b.loadDotenv()
	b.setNames("", appName)
	for _, o := range overrideFileNames {
		if _, err := os.Lstat(filepath.Join(b.dir, o)); err == nil {
			b.warn("override_ignored", o, "override files are not applied; merge what you need into "+file)
		}
	}
	data, err := readInside(b.root, filepath.Join(b.dir, file), b.lim.MaxFileBytes)
	if err != nil {
		b.block("compose_unreadable", file, readProblem(err, file))
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		b.block("compose_invalid", file, "the compose file is not valid YAML")
		return nil
	}
	budget := maxYAMLNodes
	top, ok := expandNode(doc.Content[0], &budget, 0)
	if !ok || top.Kind != yaml.MappingNode {
		b.block("compose_invalid", file, "the compose file is too large or not a mapping")
		return nil
	}
	if n := mapGet(top, "name"); n != nil && n.Kind == yaml.ScalarNode {
		b.setNames(b.interpolate(n.Value, "name"), appName)
	}
	b.rewriteServices(top)
	out, err := yaml.Marshal(top)
	if err != nil {
		b.block("compose_invalid", file, "the compose file cannot be rewritten")
		return nil
	}
	b.check(out, top)
	return out
}

// check runs the rewritten file through the same parse and validation as any
// compose deploy and derives the destination volume names from the result.
func (b *projectBuild) check(body []byte, top *yaml.Node) {
	f, err := compose.Parse(body)
	if err != nil {
		// Parser errors can quote file content, so they are not passed on.
		b.block("compose_invalid", b.report.File, "the compose file cannot be parsed here; check it with docker compose config")
		return
	}
	skipped, err := f.ApplyProfiles(nil)
	if err != nil {
		b.block("compose_rejected", b.report.File, err.Error())
		return
	}
	for _, name := range skipped {
		b.warn("profile_skipped", name, "not started, the service needs a compose profile")
	}
	for name, svc := range f.Services {
		b.report.Services = append(b.report.Services, FolderService{Name: name, Image: svc.Image})
		if svc.Node != "" {
			b.block("node_pin", name, "services pinned to a node cannot be moved in from this server")
		}
		b.envNames(svc.Environment)
		b.droppedPorts(name, svc)
	}
	sort.Slice(b.report.Services, func(i, j int) bool { return b.report.Services[i].Name < b.report.Services[j].Name })
	sort.Slice(b.report.Env, func(i, j int) bool { return b.report.Env[i].Name < b.report.Env[j].Name })
	for _, n := range f.Notices() {
		b.warn("compose_notice", n.Service, n.Message)
	}
	if err := spec.ValidateNewAppName(b.report.AppName); err != nil {
		b.block("app_name", b.report.AppName, err.Error())
		return
	}
	services, warnings, err := compose.ToDesiredServices(b.report.AppName, f)
	if err != nil {
		b.block("compose_rejected", b.report.File, err.Error())
		return
	}
	for _, w := range warnings {
		b.warn("compose_notice", "", w)
	}
	seen := map[string]bool{}
	for _, svc := range services {
		key := strings.TrimPrefix(svc.Name, b.report.AppName+"-")
		for _, v := range svc.Volumes {
			// A shared volume is copied once, by the service that owns it.
			if v.Owner != "" && v.Owner != svc.Name || seen[v.Name] {
				continue
			}
			seen[v.Name] = true
			for _, cv := range f.Services[key].Volumes {
				if cv.Name != "" && cv.ContainerPath == v.ContainerPath {
					b.report.Volumes = append(b.report.Volumes, FolderVolume{Service: key, Kind: VolumeCopy, Source: b.sourceVolume(top, cv.Name), Dest: v.Name, Target: v.ContainerPath})
				}
			}
		}
		for _, m := range svc.BindMounts {
			b.report.Volumes = append(b.report.Volumes, FolderVolume{Service: key, Kind: VolumeReuse, Source: m.HostPath, Target: m.ContainerPath})
		}
	}
	sort.SliceStable(b.report.Volumes, func(i, j int) bool { return b.report.Volumes[i].Service < b.report.Volumes[j].Service })
}

// platformVolumePrefixes are the volume names this platform creates itself.
var platformVolumePrefixes = []string{"app-", "db-", "levelrail"}

// sourceVolume is the Docker volume to copy. A compose file must not be able to
// name another app's data.
func (b *projectBuild) sourceVolume(top *yaml.Node, logical string) string {
	name := b.declaredVolume(top, logical)
	for _, prefix := range platformVolumePrefixes {
		if strings.HasPrefix(name, prefix) {
			b.block("platform_volume", logical, "the volume "+name+" belongs to this server's own apps and cannot be moved in")
			break
		}
	}
	return name
}

func (b *projectBuild) declaredVolume(top *yaml.Node, logical string) string {
	if def := mapGet(mapGet(top, "volumes"), logical); def != nil && def.Kind == yaml.MappingNode {
		if mapGet(def, "driver_opts") != nil || mapGet(def, "driver") != nil {
			b.warn("volume_driver", logical, "the volume uses a custom driver; its files are copied into an ordinary local volume")
		}
		if n := mapGet(def, "name"); n != nil && n.Value != "" {
			return b.interpolate(n.Value, "volumes")
		}
		if n := mapGet(def, "external"); n != nil && n.Value == "true" {
			return logical
		}
	}
	return b.report.Name + "_" + logical
}

func (b *projectBuild) envNames(env compose.Environment) {
	have := map[string]bool{}
	for _, e := range b.report.Env {
		have[e.Name] = true
	}
	vars := b.allVars()
	for name, value := range env {
		b.values = append(b.values, value)
		resolved, err := compose.InterpolateDeclared(value, vars)
		if err != nil {
			b.warn("variable_missing", name, "refers to a variable that .env does not set")
		}
		if have[name] {
			continue
		}
		secret := envsensitive.Name(name) || envsensitive.Value(name, resolved)
		b.report.Env = append(b.report.Env, EnvName{Name: name, Secret: secret})
		if secret {
			b.warn("secret_plain_env", name, "looks like a secret and is stored as a plain environment variable; move it to a secret afterwards")
		}
	}
}

func (b *projectBuild) allVars() map[string]string {
	out := map[string]string{}
	for k, v := range b.dotenv {
		out[k] = v
	}
	for k, v := range b.fileEnv {
		out[k] = v
	}
	return out
}

func (b *projectBuild) droppedPorts(name string, svc compose.Service) {
	published := map[int]bool{}
	for _, p := range svc.PublishedTCP {
		published[p] = true
	}
	for _, p := range svc.Ports {
		if p.HostPort != 0 && p.Protocol == "" && !published[p.ContainerPort] {
			b.warn("host_port_dropped", name, "a published host port is not kept; reach the app through a domain")
			return
		}
	}
}

func (b *projectBuild) interpolate(value, subject string) string {
	out, err := compose.InterpolateDeclared(value, b.dotenv)
	if err != nil {
		b.block("variable_missing", subject, "uses a variable that .env does not set")
		return value
	}
	return out
}

func (b *projectBuild) rewriteServices(top *yaml.Node) {
	services := mapGet(top, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return
	}
	users := map[string]int{}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, svc := services.Content[i].Value, services.Content[i+1]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		if mapGet(svc, "build") != nil {
			b.block("build", name, "build: is not carried over; use an image, or deploy this project from git")
		}
		if n := mapGet(svc, "image"); n != nil {
			n.SetString(b.interpolate(n.Value, name))
		}
		b.rewritePorts(name, mapGet(svc, "ports"))
		for vol := range b.rewriteVolumes(name, mapGet(svc, "volumes")) {
			users[vol]++
		}
		b.inlineEnvFiles(name, svc)
	}
	shareVolumes(top, users)
}

func (b *projectBuild) rewritePorts(service string, ports *yaml.Node) {
	if ports == nil || ports.Kind != yaml.SequenceNode {
		return
	}
	for _, p := range ports.Content {
		if p.Kind == yaml.ScalarNode && strings.Contains(p.Value, "$") {
			p.SetString(b.interpolate(p.Value, service))
		}
	}
}

// rewriteVolumes makes bind sources absolute and returns the named volumes used.
func (b *projectBuild) rewriteVolumes(service string, vols *yaml.Node) map[string]bool {
	named := map[string]bool{}
	if vols == nil || vols.Kind != yaml.SequenceNode {
		return named
	}
	kept := vols.Content[:0]
	for _, v := range vols.Content {
		switch v.Kind {
		case yaml.ScalarNode:
			raw := b.interpolate(v.Value, service)
			source, rest, ok := strings.Cut(raw, ":")
			if !ok {
				b.warn("anonymous_volume", service, "the anonymous volume at "+raw+" is not carried over")
				continue
			}
			if isPath(source) {
				source = b.bindSource(service, source)
			} else {
				named[source] = true
			}
			v.SetString(source + ":" + rest)
		case yaml.MappingNode:
			src, typ := mapGet(v, "source"), mapGet(v, "type")
			switch {
			case src == nil || src.Value == "":
				if typ == nil || typ.Value == "volume" {
					b.warn("anonymous_volume", service, "an anonymous volume is not carried over")
					continue
				}
			case (typ != nil && typ.Value == "bind") || isPath(src.Value):
				src.SetString(b.bindSource(service, b.interpolate(src.Value, service)))
			default:
				named[src.Value] = true
			}
		}
		kept = append(kept, v)
	}
	vols.Content = kept
	return named
}

func isPath(source string) bool {
	return strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~") || strings.Contains(source, "/")
}

// bindSource returns the real absolute host path, blocking system locations.
func (b *projectBuild) bindSource(service, source string) string {
	if strings.HasPrefix(source, "~") {
		b.block("home_path", service, "~ paths cannot be resolved here; write the full path")
		return source
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(b.dir, source)
	}
	resolved, found := resolveExisting(source)
	// Both spellings: the one written and where its symlinks lead.
	err := bindmount.ValidateHostPath(source)
	if err == nil {
		err = bindmount.ValidateHostPath(resolved)
	}
	if err != nil {
		b.block("bind_refused", service, err.Error())
	}
	if !found {
		b.warn("bind_missing", service, resolved+" does not exist yet and will start empty")
	}
	return resolved
}

// resolveExisting follows symlinks on the part of path that exists.
func resolveExisting(path string) (string, bool) {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, true
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path, false
	}
	resolved, _ := resolveExisting(parent)
	return filepath.Join(resolved, filepath.Base(path)), false
}

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// inlineEnvFiles turns env_file into ${KEY} references so no value is written into the stored file.
func (b *projectBuild) inlineEnvFiles(service string, svc *yaml.Node) {
	ref := mapGet(svc, "env_file")
	if ref == nil {
		return
	}
	mapDelete(svc, "env_file")
	items := []*yaml.Node{ref}
	if ref.Kind == yaml.SequenceNode {
		items = ref.Content
	}
	merged := map[string]string{}
	for _, item := range items {
		for k, v := range b.readEnvFile(service, item) {
			merged[k] = v
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := environmentMap(svc)
	for _, k := range keys {
		v := merged[k]
		b.values = append(b.values, v)
		if mapGet(env, k) != nil {
			continue
		}
		if !envKey.MatchString(k) {
			b.block("env_name", service, "env_file declares a variable name that cannot be carried over")
			continue
		}
		prev, ok := b.fileEnv[k]
		if !ok {
			prev, ok = b.dotenv[k]
		}
		if ok && prev != v {
			b.block("env_conflict", k, "has different values in different env files; set it per service in environment:")
			continue
		}
		b.fileEnv[k] = v
		env.Content = append(env.Content, scalar(k), scalar("${"+k+"}"))
	}
}

func (b *projectBuild) readEnvFile(service string, item *yaml.Node) map[string]string {
	path, required := item.Value, true
	if item.Kind == yaml.MappingNode {
		if p := mapGet(item, "path"); p != nil {
			path = p.Value
		}
		if r := mapGet(item, "required"); r != nil {
			required = r.Value != "false"
		}
	}
	path = b.interpolate(path, service)
	if !filepath.IsAbs(path) {
		path = filepath.Join(b.dir, path)
	}
	data, err := readInside(b.root, path, b.lim.MaxFileBytes)
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil
	}
	if err != nil {
		b.block("env_file_unreadable", service, readProblem(err, "env_file "+filepath.Base(path)))
		return nil
	}
	vars, err := compose.ParseDotenv(string(data))
	if err != nil {
		b.block("env_invalid", service, err.Error())
		return nil
	}
	return vars
}

// environmentMap returns environment: as a mapping node, converting the list form.
func environmentMap(svc *yaml.Node) *yaml.Node {
	env := mapGet(svc, "environment")
	if env != nil && env.Kind == yaml.MappingNode {
		return env
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if env == nil {
		svc.Content = append(svc.Content, scalar("environment"), out)
		return out
	}
	for _, item := range env.Content {
		k, v, _ := strings.Cut(item.Value, "=")
		out.Content = append(out.Content, scalar(k), scalar(v))
	}
	*env = *out
	return env
}

// shareVolumes keeps a volume used by several services as one volume, as compose does.
func shareVolumes(top *yaml.Node, users map[string]int) {
	vols := mapGet(top, "volumes")
	if vols == nil {
		return
	}
	for i := 0; i+1 < len(vols.Content); i += 2 {
		if users[vols.Content[i].Value] < 2 {
			continue
		}
		def := vols.Content[i+1]
		if def.Kind != yaml.MappingNode {
			*def = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
		if mapGet(def, "x-levelrail-shared") == nil {
			def.Content = append(def.Content, scalar("x-levelrail-shared"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		}
	}
}

func scalar(v string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(v)
	return n
}

func mapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

// expandNode inlines aliases and merge keys so every service can be rewritten in
// place. budget bounds alias expansion.
func expandNode(n *yaml.Node, budget *int, depth int) (*yaml.Node, bool) {
	*budget--
	if *budget < 0 || depth > 50 {
		return nil, false
	}
	if n.Kind == yaml.AliasNode {
		return expandNode(n.Alias, budget, depth+1)
	}
	out := *n
	out.Anchor, out.Content = "", nil
	var merges []*yaml.Node
	for i := 0; i < len(n.Content); i++ {
		if n.Kind == yaml.MappingNode && i%2 == 0 && i+1 < len(n.Content) && n.Content[i].Value == "<<" {
			m, ok := expandNode(n.Content[i+1], budget, depth+1)
			if !ok {
				return nil, false
			}
			if m.Kind == yaml.SequenceNode {
				merges = append(merges, m.Content...)
			} else {
				merges = append(merges, m)
			}
			i++
			continue
		}
		c, ok := expandNode(n.Content[i], budget, depth+1)
		if !ok {
			return nil, false
		}
		out.Content = append(out.Content, c)
	}
	for _, m := range merges {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if mapGet(&out, m.Content[i].Value) == nil {
				out.Content = append(out.Content, m.Content[i], m.Content[i+1])
			}
		}
	}
	return &out, true
}
