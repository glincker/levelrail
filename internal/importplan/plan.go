// build: d692d75adc99

package importplan

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// ErrEmptyInput is returned for blank input.
var ErrEmptyInput = errors.New("importplan: input is empty")

// ErrUnclassified is returned when the input matches no known source shape.
var ErrUnclassified = errors.New("importplan: could not tell what this input is")

// MaxInputBytes caps Input.Text, compose files and Dockerfiles included.
const MaxInputBytes = 512 * 1024

var (
	imageRefRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(@sha256:[a-f0-9]{64})?$`)
	})
	scpGitRe    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^git@([a-z0-9.-]+):(.+?)(\.git)?$`) })
	dockerfileR = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?im)^\s*FROM\s+\S+`) })
	composeR    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?m)^services:\s*$`) })
	repoHostRe  = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^(github\.com|gitlab\.com|bitbucket\.org|codeberg\.org)/[^/\s]+/[^/\s]+`)
	})
)

// knownForgeHosts are the hosts repoParts requires a real owner/repo path
// for, the same set repoHostRe names. Any other host (a self-hosted git
// server) has no such convention to check.
var knownForgeHosts = map[string]bool{"github.com": true, "gitlab.com": true, "bitbucket.org": true, "codeberg.org": true}

// Deps are the outside effects Plan may use; every field is optional.
type Deps struct {
	// Files reads repository files; nil disables repo inspection.
	Files FileSource
	// Detect returns a Railpack provider id for a repo; nil skips the fallback.
	Detect func(ctx context.Context, repoURL, ref string) (string, error)
}

// Classify decides what kind of input text is.
func Classify(in Input) (SourceKind, error) {
	if in.Kind != "" {
		return in.Kind, nil
	}
	t := strings.TrimSpace(in.Text)
	if t == "" {
		return "", ErrEmptyInput
	}
	first := strings.Fields(t)
	if len(first) >= 2 {
		i := 0
		if first[0] == "sudo" {
			i++
		}
		if first[i] == "docker" && i+1 < len(first) && (first[i+1] == "run" || (first[i+1] == "container" && i+2 < len(first) && first[i+2] == "run")) {
			return SourceDockerRun, nil
		}
	}
	if composeR().MatchString(t) {
		return SourceCompose, nil
	}
	if dockerfileR().MatchString(t) && (strings.Contains(t, "\n") || strings.HasPrefix(strings.ToUpper(t), "FROM ")) {
		return SourceDockerfile, nil
	}
	if strings.ContainsAny(t, " \t\n") {
		return "", ErrUnclassified
	}
	if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || scpGitRe().MatchString(t) || repoHostRe().MatchString(t) {
		return SourceRepo, nil
	}
	if imageRefRe().MatchString(t) {
		return SourceImage, nil
	}
	return "", ErrUnclassified
}

// Plan builds the deployment plan preview. It performs no writes.
func Plan(ctx context.Context, in Input, deps Deps) (*DeploymentPlan, error) {
	if len(in.Text) > MaxInputBytes {
		return nil, fmt.Errorf("importplan: input is larger than %d bytes", MaxInputBytes)
	}
	kind, err := Classify(in)
	if err != nil {
		return nil, err
	}
	var p *DeploymentPlan
	switch kind {
	case SourceRepo:
		p, err = planRepo(ctx, in, deps)
	case SourceDockerRun:
		p, err = planDockerRun(in)
	case SourceImage:
		p, err = planImage(in)
	case SourceCompose:
		p, err = planCompose(in)
	case SourceDockerfile:
		p = planDockerfile(in)
	default:
		return nil, fmt.Errorf("importplan: unknown source kind %q", kind)
	}
	if err != nil {
		return nil, err
	}
	finalize(p, in)
	if kind == SourceCompose {
		enrichStack(p, []byte(in.Text))
	}
	buildReport(p, in.Text)
	return p, nil
}

// finalize applies operator overrides, supplied env values and the missing-env list.
func finalize(p *DeploymentPlan, in Input) {
	if in.Name != "" {
		p.SuggestedName = in.Name
	}
	for i := range p.Services {
		s := &p.Services[i]
		if in.Port > 0 && len(p.Services) == 1 {
			s.Port = in.Port
		}
		for j := range s.Env {
			if v, ok := in.Env[s.Env[j].Key]; ok && v != "" {
				s.Env[j].Required = false
			}
		}
	}
	applyPorts(p)
	if p.Deploy == DeployCompose && p.Source == SourceDockerRun {
		p.ComposeYAML = generateCompose(p.Services, in.Env)
	}
	if p.Warnings == nil {
		p.Warnings = []Warning{}
	}
	p.MissingRequiredEnv = missingRequired(p.Services)
	if p.MissingRequiredEnv == nil {
		p.MissingRequiredEnv = []string{}
	}
}

// splitImage returns repository, tag and digest of an image reference.
func splitImage(ref string) (repo, tag, digest string) {
	if i := strings.Index(ref, "@"); i >= 0 {
		digest = ref[i+1:]
		ref = ref[:i]
	}
	last := ref[strings.LastIndex(ref, "/")+1:]
	if i := strings.LastIndex(last, ":"); i >= 0 {
		tag = last[i+1:]
		ref = ref[:len(ref)-len(last)+i]
	}
	return ref, tag, digest
}

func imageBaseName(ref string) string {
	repo, _, _ := splitImage(ref)
	name := repo[strings.LastIndex(repo, "/")+1:]
	return slugify(name)
}

var nonSlugRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`[^a-z0-9]+`) })

func slugify(s string) string {
	s = strings.Trim(nonSlugRe().ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		return "app"
	}
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	return s
}

// wellKnownPorts hints the container port of popular images.
var wellKnownPorts = map[string]int{
	"nginx": 80, "httpd": 80, "caddy": 80, "traefik": 80, "postgres": 5432, "redis": 6379,
	"mysql": 3306, "mariadb": 3306, "mongo": 27017, "minio": 9000, "portainer-ce": 9000,
	"n8n": 5678, "vaultwarden": 80, "jellyfin": 8096, "grafana": 3000, "ghost": 2368,
	"wordpress": 80, "uptime-kuma": 3001, "memcached": 11211, "rabbitmq": 5672,
}

func imageWarnings(ref string) []Warning {
	_, tag, digest := splitImage(ref)
	if digest == "" && (tag == "" || tag == "latest") {
		return []Warning{{Code: "unpinned_tag", Message: "image uses the latest tag, which can change between deploys; pin a version or digest for repeatable rollbacks"}}
	}
	return nil
}

func planImage(in Input) (*DeploymentPlan, error) {
	ref := strings.TrimSpace(in.Text)
	if !imageRefRe().MatchString(ref) {
		return nil, fmt.Errorf("importplan: %q is not a valid image reference", ref)
	}
	name := imageBaseName(ref)
	svc := ServicePlan{Name: name, Image: ref, Build: BuildImage, BuildReason: "prebuilt image reference, pulled as is"}
	p := &DeploymentPlan{Source: SourceImage, SuggestedName: name, Deploy: DeployApp, Services: []ServicePlan{svc}, Warnings: imageWarnings(ref)}
	if port, ok := wellKnownPorts[name]; ok {
		p.Services[0].Port = port
	} else {
		p.Warnings = append(p.Warnings, Warning{Code: "port_unknown", Message: "the container port is not known for this image; set it before deploying"})
	}
	return p, nil
}

func planDockerRun(in Input) (*DeploymentPlan, error) {
	dr, err := parseDockerRun(in.Text)
	if err != nil {
		return nil, err
	}
	name := dr.Name
	if name == "" {
		name = imageBaseName(dr.Image)
	}
	name = slugify(name)
	svc := ServicePlan{
		Name: name, Image: dr.Image, Build: BuildImage, BuildReason: "image from the docker run command",
		Ports: dr.Ports, Command: dr.Command, Entrypoint: dr.Entrypoint, Env: dr.Env,
		Volumes: dr.Volumes, Restart: dr.Restart, MemoryBytes: dr.Memory, NanoCPUs: dr.NanoCPUs,
		runtime: dr.runtimeKeys(),
	}
	warns := append(imageWarnings(dr.Image), dr.Warnings...)
	switch first := routedTCP(dr.Ports, nil); {
	case first > 0:
		svc.Port = first
	default:
		if port, ok := wellKnownPorts[imageBaseName(dr.Image)]; ok {
			svc.Port = port
		} else {
			warns = append(warns, Warning{Code: "port_unknown", Message: "no -p flag was given, so no container port is known; set one before deploying"})
		}
	}
	deploy := DeployApp
	if len(dr.Volumes) > 0 || len(dr.Command) > 0 || len(dr.Entrypoint) > 0 || dr.Restart != "" || len(svc.runtime) > 0 {
		deploy = DeployCompose
	}
	return &DeploymentPlan{Source: SourceDockerRun, SuggestedName: name, Deploy: deploy, Services: []ServicePlan{svc}, Warnings: warns}, nil
}

var varRefRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\$(?:\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?-)([^}]*))?\}|([A-Za-z_][A-Za-z0-9_]*))`)
})

// parseDockerfile extracts ports and ENV entries; the text is never executed.
func parseDockerfile(text string) (ports []int, env []EnvVar) {
	ports, env, _ = scanDockerfile(text)
	return ports, env
}

// scanDockerfile resolves EXPOSE variables from ENV and ARG defaults. unresolved means EXPOSE
// is present but yields no port, so callers must not substitute a guess.
func scanDockerfile(text string) (ports []int, env []EnvVar, unresolved bool) {
	args, vars, envSet := map[string]string{}, map[string]string{}, map[string]bool{}
	// Only the final stage and the stages it builds on reach the image, so ports are tracked per stage.
	type stage struct {
		vars    map[string]string
		ports   []int
		exposed bool
	}
	stages := map[string]*stage{}
	cur := &stage{vars: vars}
	inStage := false
	for _, line := range dockerfileLines(text) {
		instr, rest := line, ""
		if i := strings.IndexAny(line, " \t"); i > 0 {
			instr, rest = line[:i], strings.TrimSpace(line[i:])
		}
		switch strings.ToUpper(instr) {
		case "FROM":
			f := strings.Fields(rest)
			for len(f) > 0 && strings.HasPrefix(f[0], "--") {
				f = f[1:]
			}
			vars, envSet, inStage = map[string]string{}, map[string]bool{}, true
			next := &stage{vars: vars}
			if len(f) > 0 {
				if base := stages[strings.ToLower(f[0])]; base != nil {
					maps.Copy(vars, base.vars)
					next.ports, next.exposed = slices.Clone(base.ports), base.exposed
				}
			}
			cur = next
			if len(f) > 2 && strings.EqualFold(f[1], "AS") {
				stages[strings.ToLower(f[2])] = cur
			}
		case "ARG":
			toks, err := Tokenize(rest)
			if err != nil {
				continue
			}
			for _, t := range toks {
				k, v, ok := strings.Cut(t, "=")
				if ok {
					v, ok = expandVars(v, vars)
				} else {
					v, ok = args[k]
				}
				if ok && !envSet[k] {
					vars[k] = v
					if !inStage {
						args[k] = v
					}
				}
			}
		case "ENV":
			entries := parseEnvInstruction(rest)
			env = append(env, entries...)
			next := map[string]string{}
			for _, kv := range envPairs(rest) {
				envSet[kv[0]] = true
				if v, ok := expandVars(kv[1], vars); ok {
					next[kv[0]] = v
				} else {
					delete(vars, kv[0])
				}
			}
			maps.Copy(vars, next)
		case "EXPOSE":
			cur.exposed = true
			for _, f := range strings.Fields(rest) {
				v, ok := expandVars(f, vars)
				if !ok {
					continue
				}
				for _, p := range strings.Fields(v) {
					p, _, _ = strings.Cut(p, "/")
					var n int
					if _, err := fmt.Sscanf(p, "%d", &n); err == nil && n > 0 && n < 65536 {
						cur.ports = append(cur.ports, n)
					}
				}
			}
		}
	}
	return cur.ports, env, cur.exposed && len(cur.ports) == 0
}

// dockerfileLines returns instructions with continuations joined and comments dropped.
func dockerfileLines(text string) []string {
	var out []string
	var cur strings.Builder
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "#") {
			continue
		}
		if head, ok := strings.CutSuffix(l, "\\"); ok {
			cur.WriteString(head + " ")
			continue
		}
		cur.WriteString(l)
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// expandVars substitutes $VAR, ${VAR}, ${VAR-d} and ${VAR:-d}; false if anything stays unknown.
func expandVars(s string, vars map[string]string) (string, bool) {
	ok := true
	out := varRefRe().ReplaceAllStringFunc(s, func(ref string) string {
		m := varRefRe().FindStringSubmatch(ref)
		v, set := vars[m[1]+m[4]]
		if m[2] != "" && (!set || (v == "" && m[2] == ":-")) {
			v, set = expandVars(m[3], vars)
		}
		ok = ok && set
		return v
	})
	return out, ok && !strings.Contains(out, "${")
}

func parseEnvInstruction(rest string) []EnvVar {
	var out []EnvVar
	for _, kv := range envPairs(rest) {
		out = append(out, newEnvVar(kv[0], kv[1], "Dockerfile ENV"))
	}
	return out
}

// envPairs returns the raw key/value pairs of one ENV instruction, in both syntaxes.
func envPairs(rest string) [][2]string {
	toks, err := Tokenize(strings.TrimSpace(rest))
	if err != nil || len(toks) == 0 {
		return nil
	}
	var out [][2]string
	if strings.Contains(toks[0], "=") {
		for _, t := range toks {
			if k, v, ok := strings.Cut(t, "="); ok && envKeyRe.MatchString(k) {
				out = append(out, [2]string{k, v})
			}
		}
		return out
	}
	if envKeyRe.MatchString(toks[0]) {
		out = append(out, [2]string{toks[0], strings.Join(toks[1:], " ")})
	}
	return out
}

func planDockerfile(in Input) *DeploymentPlan {
	ports, env, unresolved := scanDockerfile(in.Text)
	svc := ServicePlan{Name: "app", Build: BuildDockerfile, BuildReason: "Dockerfile snippet", Env: mergeEnv(env)}
	if len(ports) > 0 {
		svc.Port = ports[0]
	}
	p := &DeploymentPlan{Source: SourceDockerfile, SuggestedName: "app", Deploy: DeployNone, Services: []ServicePlan{svc}}
	p.Warnings = append(p.Warnings, Warning{Code: "needs_repo", Message: "a Dockerfile alone has no build context; put it in a git repository and import the repository URL to deploy"})
	if len(ports) == 0 {
		msg := "the Dockerfile has no EXPOSE line"
		if unresolved {
			msg = "the Dockerfile EXPOSE uses a variable with no default; set the port the app listens on"
		}
		p.Warnings = append(p.Warnings, Warning{Code: "port_unknown", Message: msg})
	}
	return p
}

func domainHint(name string) string {
	if name == "" {
		return ""
	}
	return name + ".example.com"
}

// repoParts parses a repo URL into a normalized https URL, owner and repo name.
func repoParts(raw string) (normalized, repo string, err error) {
	raw = strings.TrimSpace(raw)
	if m := scpGitRe().FindStringSubmatch(raw); m != nil {
		raw = "https://" + m[1] + "/" + m[2]
	} else if repoHostRe().MatchString(raw) {
		raw = "https://" + raw
	}
	u, perr := url.Parse(raw)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", fmt.Errorf("importplan: repo URL must be http or https: %q", raw)
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	host := strings.ToLower(u.Hostname())
	if segs[0] == "" {
		// No path at all (e.g. "https://git.example.com"): nothing here
		// to name the app after.
		return "", "", fmt.Errorf("importplan: repo URL has no path to name the app after: %q", raw)
	}
	if knownForgeHosts[host] && (len(segs) < 2 || segs[1] == "") {
		// github.com/gitlab.com/bitbucket.org/codeberg.org all require a
		// real owner/repo path; a bare "github.com/onlyowner" can't be a
		// real repo there. A self-hosted git server has no such
		// convention to check, so it falls through to the single-segment
		// case below instead: see F-023, a plain git HTTP
		// URL like "https://git.example.com/myrepo.git" with no owner
		// segment at all.
		return "", "", fmt.Errorf("importplan: repo URL needs an owner and a repository on %s: %q", host, raw)
	}
	// GitLab supports arbitrary-depth subgroups, so its repo is always
	// the path's last segment. Every other known forge host is a fixed
	// owner/repo (segs[1]); a self-hosted git server with just one path
	// segment (no owner namespace) uses that segment directly. This
	// owner/repo split is best-effort metadata for the suggested app
	// name, not a hard requirement: any syntactically valid http(s) git
	// URL that reaches this point gets a plan.
	last := 0
	switch {
	case strings.Contains(host, "gitlab"):
		last = len(segs) - 1
	case len(segs) >= 2:
		last = 1
	}
	repo = strings.TrimSuffix(segs[last], ".git")
	segs = append(segs[:last:last], repo)
	u.Path = "/" + strings.Join(segs, "/")
	return u.String(), repo, nil
}
