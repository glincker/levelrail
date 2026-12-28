package iac

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/kit/pathfilter"
)

// sourceFields is the spec.source block: the repository an app is built from.
// A nil or empty optional member is unmanaged, so the live value stays.
type sourceFields struct {
	Repository string `json:"repository" yaml:"repository"`
	Branch     string `json:"branch,omitempty" yaml:"branch,omitempty"`
	// Connection is the label of a saved git connection; never a token.
	Connection       string    `json:"connection,omitempty" yaml:"connection,omitempty"`
	Trigger          string    `json:"trigger,omitempty" yaml:"trigger,omitempty"`
	Branches         *[]string `json:"branches,omitempty" yaml:"branches,omitempty"`
	Tags             *[]string `json:"tags,omitempty" yaml:"tags,omitempty"`
	Previews         *bool     `json:"previews,omitempty" yaml:"previews,omitempty"`
	WaitForCI        *bool     `json:"waitForCI,omitempty" yaml:"waitForCI,omitempty"`
	RequiredChecks   *[]string `json:"requiredChecks,omitempty" yaml:"requiredChecks,omitempty"`
	DependencyFilter *bool     `json:"dependencyFilter,omitempty" yaml:"dependencyFilter,omitempty"`
	Submodules       *bool     `json:"submodules,omitempty" yaml:"submodules,omitempty"`
	LFS              *bool     `json:"lfs,omitempty" yaml:"lfs,omitempty"`
	ReportStatus     *bool     `json:"reportStatus,omitempty" yaml:"reportStatus,omitempty"`
}

// buildFields is service.build of an app built from its source. Path is
// relative to BaseDirectory, as in app.yaml. Watch paths are unmanaged when nil.
type buildFields struct {
	Type             string    `json:"type"`
	Path             string    `json:"path,omitempty"`
	BaseDirectory    string    `json:"baseDirectory,omitempty"`
	Command          string    `json:"command,omitempty"`
	Publish          string    `json:"publish,omitempty"`
	WatchPaths       *[]string `json:"watchPaths,omitempty"`
	WatchPathsIgnore *[]string `json:"watchPathsIgnore,omitempty"`
	// Args and Secrets (names only) are unmanaged when absent.
	Args    map[string]string `json:"args,omitempty"`
	Secrets []string          `json:"secrets,omitempty"`
}

type wireGitSource struct {
	RepoURL            string         `json:"repo_url"`
	Branch             string         `json:"branch"`
	BuildType          string         `json:"build_type"`
	BuildPath          string         `json:"build_path"`
	BaseDirectory      string         `json:"base_directory"`
	BuildCommand       string         `json:"build_command"`
	PublishDir         string         `json:"publish_dir"`
	StaticSPA          bool           `json:"static_spa"`
	TriggerMode        string         `json:"trigger_mode"`
	ComposePath        string         `json:"compose_path"`
	Services           map[string]any `json:"services"`
	AdditionalServices map[string]any `json:"additional_services"`
	PreviewEnabled     bool           `json:"preview_enabled"`
	DeployPaths        []string       `json:"deploy_paths"`
	DeployPathsIgnore  []string       `json:"deploy_paths_ignore"`
	ReportStatus       bool           `json:"report_status"`
	WaitForCI          bool           `json:"wait_for_ci"`
	CIRequiredChecks   []string       `json:"ci_required_checks"`
	TagPattern         string         `json:"tag_pattern"`
	BranchPattern      string         `json:"branch_pattern"`
	DependencyFilter   bool           `json:"dependency_filter"`
	FetchSubmodules    bool           `json:"fetch_submodules"`
	FetchLFS           bool           `json:"fetch_lfs"`
	ConnectionID       string         `json:"connection_id"`
	// BuildArgs and BuildSecretNames are what builds of this source receive.
	BuildArgs        map[string]string `json:"build_args"`
	BuildSecretNames []string          `json:"build_secret_names"`
	Connection       *struct {
		Label string `json:"label"`
	} `json:"connection"`
}

// connectionLabel is empty for a source with no connection, or a removed one.
func (g *wireGitSource) connectionLabel() string {
	// ref: 5a88afd0f68b
	if g.Connection == nil {
		return ""
	}
	return g.Connection.Label
}

// fanOut names what makes one source build more than its own app, or "".
func (g *wireGitSource) fanOut() string {
	switch {
	case g.ComposePath != "":
		return "a compose file"
	case len(g.Services) > 0 || len(g.AdditionalServices) > 0:
		return "several services"
	}
	return ""
}

type wireGitConnection struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	InstanceURL string `json:"instance_url"`
	Authorized  bool   `json:"authorized"`
}

var (
	scpRepoRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^\s:][^\s]*$`)
	gitBranchRe  = regexp.MustCompile(`^[A-Za-z0-9_][^\s~^:?*\[\\\x00-\x1f\x7f]*$`)
	sourceBuilds = []string{spec.BuildDockerfile, spec.BuildRailpack, spec.BuildStatic}
)

func isSSHRepo(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "ssh://") || scpRepoRe.MatchString(raw)
}

// checkRepository accepts http, https and ssh addresses without a credential.
// The address itself is never echoed when it could hold one.
func checkRepository(raw string) error {
	if scpRepoRe.MatchString(raw) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("repository must be an https, http or ssh address, such as https://github.com/acme/shop")
	}
	_, hasPassword := u.User.Password()
	switch u.Scheme {
	case "https", "http":
		if u.User != nil {
			return errors.New("repository must not hold a user name or token; name a saved git connection in source.connection instead")
		}
	case "ssh":
		if hasPassword {
			return errors.New("repository must not hold a password; add the app's SSH deploy key to the repository instead")
		}
	default:
		return errors.New("repository must use https, http or ssh")
	}
	if strings.Trim(u.Path, "/") == "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("repository must be the address of one repository, without a query or fragment")
	}
	return nil
}

// withoutUserinfo drops a user name and token from an http address, for display and comparison.
func withoutUserinfo(raw string) (clean string, had bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil || (u.Scheme != "https" && u.Scheme != "http") {
		return raw, false
	}
	u.User = nil
	return u.String(), true
}

// sameRepository compares like the API does when it decides to keep a saved credential.
func sameRepository(a, b string) bool {
	norm := func(s string) string {
		s, _ = withoutUserinfo(s)
		return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git"))
	}
	return norm(a) == norm(b)
}

// repoOnInstance reports whether repo has the host and port of a git connection.
func repoOnInstance(repo, instance string) bool {
	r, err := url.Parse(repo)
	if err != nil {
		return false
	}
	i, err := url.Parse(instance)
	if err != nil || i.Host == "" || (r.Scheme != "https" && (r.Scheme != "http" || i.Scheme != "http")) {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "http" {
			return "80"
		}
		return "443"
	}
	return strings.EqualFold(r.Hostname(), i.Hostname()) && port(r) == port(i)
}

func listPtr(in []string) *[]string {
	out := append([]string{}, in...)
	return &out
}

func patternList(in []string) *[]string {
	return listPtr(spec.ParseRefPatterns(strings.Join(in, "\n")))
}

// buildSource validates spec.source against the build it feeds.
func buildSource(node *yaml.Node, svc *spec.Service, s *issueSink, opts Options) (*sourceFields, *buildFields) {
	const p = "spec.service.build."
	b := svc.Build
	if node == nil {
		if b.Type != spec.BuildImage {
			s.at(p+"type", "build.type %s needs spec.source with the repository to build; without it an app runs a prebuilt image (build.type image)", b.Type)
		}
		return nil, nil
	}
	substituteScalar(mapValue(node, "branch"), "spec.source.branch", s, opts)
	var src sourceFields
	if err := node.Decode(&src); err != nil {
		s.at("spec.source", "%v", err)
		return nil, nil
	}
	if err := checkRepository(src.Repository); err != nil {
		s.at("spec.source.repository", "%v", err)
	}
	if src.Branch != "" && (!gitBranchRe.MatchString(src.Branch) || strings.Contains(src.Branch, "..")) {
		s.at("spec.source.branch", "branch %q is not a valid branch name", src.Branch)
	}
	if src.Connection != "" && isSSHRepo(src.Repository) {
		s.at("spec.source.connection", "a git connection works over https; use the https address of the repository, or drop connection and use the app's SSH deploy key")
	}
	for name, list := range map[string]**[]string{"branches": &src.Branches, "tags": &src.Tags} {
		if *list == nil {
			continue
		}
		if err := spec.ValidateRefPatterns(strings.Join(**list, "\n"), spec.RefPatternLimits{}); err != nil {
			s.at("spec.source."+name, "%v", err)
		}
		*list = patternList(**list)
	}
	if !slices.Contains(sourceBuilds, b.Type) {
		s.at(p+"type", "spec.source builds with build.type dockerfile, railpack or static, not %s", b.Type)
		return nil, nil
	}
	if len(svc.Routes) > 0 || len(svc.Headers) > 0 || svc.Static != nil {
		s.at("spec.service", "routes, headers and static options are not supported for a site built from a repository; set them from the dashboard or CLI")
	}
	if svc.Port == 0 && len(svc.PublishedPorts) == 0 {
		s.at("spec.service.port", "port is required: the container port the built app listens on")
	}
	bf, err := buildFieldsFrom(b)
	if err != nil {
		s.at("spec.service.build", "%v", err)
		return nil, nil
	}
	return &src, bf
}

func buildFieldsFrom(b spec.Build) (*buildFields, error) {
	base, err := spec.NormalizeRepoPath("baseDirectory", b.BaseDirectory)
	if err != nil {
		return nil, err
	}
	rel, err := spec.NormalizeRepoPath("path", b.Path)
	if err != nil {
		return nil, err
	}
	out := &buildFields{Type: b.Type, Path: rel, BaseDirectory: base, Command: b.Command, Publish: b.Publish, Args: b.Args, Secrets: b.Secrets}
	if _, err := spec.ResolveGitBuild(out.Type, out.BaseDirectory, out.repoPath()); err != nil {
		return nil, err
	}
	if err := (pathfilter.Filter{Paths: b.WatchPaths, Ignore: b.WatchPathsIgnore}).Validate(); err != nil {
		return nil, fmt.Errorf("watch paths: %w", err)
	}
	if b.WatchPaths != nil {
		out.WatchPaths = listPtr(b.WatchPaths)
	}
	if b.WatchPathsIgnore != nil {
		out.WatchPathsIgnore = listPtr(b.WatchPathsIgnore)
	}
	return out, nil
}

// repoPath is Path relative to the repository root, the form the API stores.
func (b *buildFields) repoPath() string {
	if b.Path == "" {
		return ""
	}
	return path.Join(b.BaseDirectory, b.Path)
}

// sourceFromWire builds the comparable live shape, every member filled in.
func sourceFromWire(g *wireGitSource) (sourceFields, buildFields) {
	flag := func(v bool) *bool { return &v }
	repo, _ := withoutUserinfo(g.RepoURL)
	src := sourceFields{
		Repository: repo, Branch: g.Branch, Connection: g.connectionLabel(), Trigger: g.TriggerMode,
		Branches: patternList([]string{g.BranchPattern}), Tags: patternList([]string{g.TagPattern}),
		Previews: flag(g.PreviewEnabled), WaitForCI: flag(g.WaitForCI), RequiredChecks: listPtr(g.CIRequiredChecks),
		DependencyFilter: flag(g.DependencyFilter), Submodules: flag(g.FetchSubmodules), LFS: flag(g.FetchLFS), ReportStatus: flag(g.ReportStatus),
	}
	b := buildFields{Type: g.BuildType, Path: g.BuildPath, BaseDirectory: g.BaseDirectory, Command: g.BuildCommand, Publish: g.PublishDir,
		WatchPaths: listPtr(g.DeployPaths), WatchPathsIgnore: listPtr(g.DeployPathsIgnore),
		Args: g.BuildArgs, Secrets: g.BuildSecretNames}
	if b.Type == "" {
		b.Type = spec.BuildDockerfile
	}
	if rb, err := spec.ResolveGitBuild(b.Type, g.BaseDirectory, g.BuildPath); err == nil {
		b.Path, b.BaseDirectory = rb.Path, rb.BaseDirectory
	}
	return src, b
}

func gitSourceKey(app string) string { return "git-source/" + app }

const keyGitConnections = "git-connections"

// gitSourceOf reads an app's connected repository; an app without one stays nil.
func (l loader) gitSourceOf(ctx context.Context, app string) error {
	la, ok := l.st.apps[app]
	if !ok {
		return nil
	}
	var g wireGitSource
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/git-source", &g); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return l.st.note(gitSourceKey(app), fmt.Errorf("read git source of %s: %w", app, err))
	}
	la.source = &g
	return nil
}

// gitConnections lists saved git connections only when an App names one.
func (l loader) gitConnections(ctx context.Context, res []*Resource) error {
	named := func(r *Resource) bool {
		src, _ := r.Fields["source"].(map[string]any)
		return r.Kind == KindApp && stringField(src, "connection") != ""
	}
	if !slices.ContainsFunc(res, named) {
		return nil
	}
	var all []wireGitConnection
	if err := l.fetch(ctx, keyGitConnections, "list git connections", "/api/v1/git-connections", &all); err != nil {
		return err
	}
	for _, c := range all {
		l.st.gitConns[c.Label] = append(l.st.gitConns[c.Label], c)
	}
	return nil
}
