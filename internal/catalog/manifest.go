package catalog

import (
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/lazyre"
)

// Generate kinds an env prompt may ask for, mapped onto the compose
// magic-var kinds that generate and persist a value per app.
var generateKinds = map[string]string{
	"password": "PASSWORD",
	"user":     "USER",
	"hex":      "HEX",
	"base64":   "BASE64",
}

const (
	// MaxManifestTags caps tags per template so cards and filters stay readable.
	MaxManifestTags = 6
	// MaxManifestTagLength caps one tag slug in characters.
	MaxManifestTagLength = 24
)

// Manifest is one template directory: template.yaml plus the compose file it names.
type Manifest struct {
	ID               string `yaml:"id" json:"id"`
	Name             string `yaml:"name" json:"name"`
	Description      string `yaml:"description" json:"description"`
	Icon             string `yaml:"icon" json:"icon,omitempty"`
	Category         string `yaml:"category" json:"category"`
	DocumentationURL string `yaml:"documentation_url" json:"documentation_url"`
	// Marketplace listing fields. All optional for entries that predate the
	// marketplace; ValidateSubmission requires them for new manifests.
	SourceRepo   string           `yaml:"source_repo" json:"source_repo,omitempty"`
	License      string           `yaml:"license" json:"license,omitempty"`
	LicenseClass string           `yaml:"license_class" json:"license_class,omitempty"`
	LicenseURL   string           `yaml:"license_url" json:"license_url,omitempty"`
	HostedUse    string           `yaml:"hosted_use" json:"hosted_use,omitempty"`
	Listing      *ManifestListing `yaml:"listing" json:"listing,omitempty"`
	Status       string           `yaml:"status" json:"status,omitempty"`
	StatusReason string           `yaml:"status_reason" json:"status_reason,omitempty"`
	ReplacedBy   string           `yaml:"replaced_by" json:"replaced_by,omitempty"`
	Aliases      []string         `yaml:"aliases" json:"aliases,omitempty"`
	// Tags are lowercase search and filter slugs, at most MaxManifestTags of them.
	Tags                   []string             `yaml:"tags,omitempty" json:"tags,omitempty"`
	FirstRun               []string             `yaml:"first_run" json:"first_run,omitempty"`
	ComposeFile            string               `yaml:"compose_file" json:"-"`
	RecommendedMemoryBytes int64                `yaml:"recommended_memory_bytes" json:"recommended_memory_bytes,omitempty"`
	Env                    []EnvPrompt          `yaml:"env" json:"env,omitempty"`
	Domains                []DomainPrompt       `yaml:"domains" json:"domains,omitempty"`
	Healthcheck            *ManifestHealthcheck `yaml:"healthcheck" json:"healthcheck,omitempty"`
	// FirstBootSeconds is how long a slow first start may take before the install is judged failed. It is capped by the first_boot_max_seconds runtime setting.
	FirstBootSeconds int `yaml:"first_boot_seconds" json:"first_boot_seconds,omitempty"`
	// ConsoleCommand is the argv "apps console" runs in the container. It must read any secret from the container env, never carry one.
	ConsoleCommand []string `yaml:"console_command" json:"console_command,omitempty"`
	// Capabilities declares every elevated compose key the template uses, each with a reason.
	Capabilities []ManifestCapability `yaml:"capabilities" json:"capabilities,omitempty"`
	// AgentRuntime is set on AI agent runtime templates (see agent_runtime.go).
	AgentRuntime *AgentRuntime `yaml:"agent_runtime,omitempty" json:"agent_runtime,omitempty"`
	// RequiresKernelModules names host kernel modules that must already be loaded; the container is never given SYS_MODULE to load them.
	RequiresKernelModules []string `yaml:"requires_kernel_modules" json:"-"`
	// HostRequirements lists kernel settings the host must meet for the app to run well; unmet ones warn at install, never block.
	HostRequirements []HostRequirement `yaml:"host_requirements,omitempty" json:"host_requirements,omitempty"`
	// Platforms lists the linux/<arch> pairs the images support; empty means unverified.
	Platforms []string `yaml:"platforms,omitempty" json:"-"`
	// Access says how to get in after an install, and Mail how to connect a sending provider. The template detail serves both.
	Access *Access `yaml:"access,omitempty" json:"-"`
	Mail   *Mail   `yaml:"mail,omitempty" json:"-"`
	// RequiresGPU marks a template that reserves an NVIDIA GPU.
	RequiresGPU bool   `yaml:"requires_gpu,omitempty" json:"-"`
	Compose     string `yaml:"-" json:"-"`
}

// HostRequirement is one minimum a host kernel setting must meet, such as vm.max_map_count.
type HostRequirement struct {
	Check string `yaml:"check" json:"check"`
	Min   int64  `yaml:"min" json:"min"`
}

// EnvPrompt is one ${KEY} placeholder the installer asks for.
type EnvPrompt struct {
	Key         string `yaml:"key" json:"key"`
	Label       string `yaml:"label" json:"label,omitempty"`
	Description string `yaml:"description" json:"description,omitempty"`
	Default     string `yaml:"default" json:"default,omitempty"`
	Generate    string `yaml:"generate" json:"generate,omitempty"`
	Length      int    `yaml:"length" json:"length,omitempty"`
	Required    bool   `yaml:"required" json:"required,omitempty"`
	Secret      bool   `yaml:"secret" json:"secret,omitempty"`
	// Type "file" makes the prompt a config file mounted into Service at Path; Default is its body. Empty means a plain env value.
	Type    string `yaml:"type" json:"type,omitempty"`
	Service string `yaml:"service" json:"service,omitempty"`
	Path    string `yaml:"path" json:"path,omitempty"`
	Mode    string `yaml:"mode" json:"mode,omitempty"`
}

// DomainPrompt is a service the installer offers to put behind a domain.
type DomainPrompt struct {
	Service     string `yaml:"service" json:"service"`
	Port        int    `yaml:"port" json:"port"`
	Description string `yaml:"description" json:"description,omitempty"`
}

// ManifestHealthcheck is the HTTP check that proves an install actually serves.
type ManifestHealthcheck struct {
	Service string `yaml:"service" json:"service"`
	Port    int    `yaml:"port" json:"port"`
	Path    string `yaml:"path" json:"path"`
	// Expect is the status the path answers when it is not 200 to 399 (401 or 403 behind a login).
	Expect int `yaml:"expect" json:"expect,omitempty"`
	// Kind is http (default) or tcp for services with no HTTP surface.
	Kind string `yaml:"kind" json:"kind,omitempty"`
	// Reason says why the default check cannot be used (no shell, answers 404 with no routes). A 4xx Expect other than 401 or 403 needs it; a tcp kind should carry one.
	Reason string `yaml:"reason" json:"reason,omitempty"`
}

// ManifestListing says who stands behind the entry.
type ManifestListing struct {
	By        string `yaml:"by" json:"by"`
	VendorOrg string `yaml:"vendor_org" json:"vendor_org,omitempty"`
	Proof     string `yaml:"proof" json:"proof,omitempty"`
}

// InstallInput is what an operator supplies when installing a manifest.
type InstallInput struct {
	Env     map[string]string
	Domains map[string]string
}

var (
	// domainDefaultPattern is a prompt that follows the app's domain until the installer sets it.
	domainDefaultPattern = lazyre.New(`\$\{SERVICE_(?:URL|FQDN)_[A-Z0-9_]+:-(\$\{([A-Z][A-Z0-9_]*)\})\}`)
	placeholderPattern   = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)\}`)
	envKeyPattern        = lazyre.New(`^[A-Z][A-Z0-9_]*$`)
	idPattern            = lazyre.New(`^[a-z0-9][a-z0-9-]*$`)
	tagPattern           = lazyre.New(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	hostnamePattern      = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Render returns the manifest's compose file with every prompt filled in.
// Values are substituted into parsed YAML scalars, never into raw text, so
// an operator value cannot change the document's structure. With
// allowMissing, a required prompt with no value becomes an unresolved
// magic var, which the deploy path reports as "needs configuration".
func (m Manifest) Render(in InstallInput, allowMissing bool) (string, error) {
	values, err := m.promptValues(in.Env, allowMissing)
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(m.Compose), &doc); err != nil {
		return "", fmt.Errorf("template %s: parse compose: %w", m.ID, err)
	}
	substituteDoc(&doc, values, m.composeValues(in.Env, values), m.overridden(in.Env))
	if err := m.addFiles(&doc, in.Env, values, allowMissing); err != nil {
		return "", err
	}
	if err := m.addDomains(&doc, in.Domains); err != nil {
		return "", err
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return "", fmt.Errorf("template %s: render compose: %w", m.ID, err)
	}
	return string(out), nil
}

func (m Manifest) promptValues(supplied map[string]string, allowMissing bool) (map[string]string, error) {
	values := make(map[string]string, len(m.Env))
	var missing []string
	for _, p := range m.Env {
		if p.isFile() {
			continue
		}
		v := supplied[p.Key]
		switch {
		case v != "":
		case p.Generate != "":
			v = generatedToken(p)
		case p.Default != "":
			v = p.Default
		case p.Required && allowMissing:
			v = "${SERVICE_PROMPT_" + p.Key + "}"
		case p.Required:
			missing = append(missing, p.Key)
		}
		values[p.Key] = v
	}
	for k := range supplied {
		if !m.hasPrompt(k) {
			return nil, fmt.Errorf("template %s has no setting %q", m.ID, k)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("template %s needs a value for: %s", m.ID, strings.Join(missing, ", "))
	}
	return values, nil
}

func generatedToken(p EnvPrompt) string {
	kind := generateKinds[p.Generate]
	if p.Length > 0 {
		return "${SERVICE_" + kind + "_" + strconv.Itoa(p.Length) + "_" + p.Key + "}"
	}
	return "${SERVICE_" + kind + "_" + p.Key + "}"
}

func (m Manifest) hasPrompt(key string) bool {
	for _, p := range m.Env {
		if p.Key == key {
			return true
		}
	}
	return false
}

// overridden names the prompts set to something other than their default.
func (m Manifest) overridden(set map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, p := range m.Env {
		if v := set[p.Key]; v != "" && v != p.Default {
			out[p.Key] = true
		}
	}
	return out
}

// followDomain drops the domain default of overridden prompts, so an operator's value wins over the app's domain.
func followDomain(s string, overridden map[string]bool) string {
	return domainDefaultPattern.ReplaceAllStringFunc(s, func(tok string) string {
		if m := domainDefaultPattern.FindStringSubmatch(tok); overridden[m[2]] {
			return m[1]
		}
		return tok
	})
}

// composeValues is values with what the operator typed escaped against deploy interpolation.
func (m Manifest) composeValues(supplied, values map[string]string) map[string]string {
	out := maps.Clone(values)
	for _, p := range m.Env {
		if v := supplied[p.Key]; v != "" && !p.isFile() {
			out[p.Key] = p.composeValue(v)
		}
	}
	return out
}

func (p EnvPrompt) composeValue(v string) string {
	if v == p.Default {
		return v
	}
	return escapeUserValue(v)
}

// escapeUserValue doubles every "$" outside a SERVICE_ token, which a user may type on purpose.
func escapeUserValue(v string) string {
	escape := func(s string) string { return strings.ReplaceAll(s, "$", "$$") }
	var b strings.Builder
	last, from := 0, 0
	for _, mv := range compose.FindMagicVars(v) {
		i := from + strings.Index(v[from:], mv.Token)
		from = i + len(mv.Token)
		if i > 0 && v[i-1] == '$' {
			continue
		}
		b.WriteString(escape(v[last:i]))
		b.WriteString(mv.Token)
		last = from
	}
	b.WriteString(escape(v[last:]))
	return b.String()
}

func unescapeUserValue(v string) string { return strings.ReplaceAll(v, "$$", "$") }

// substituteDoc leaves configs and secrets raw: deploy never unescapes file bodies.
func substituteDoc(doc *yaml.Node, raw, escaped map[string]string, overridden map[string]bool) {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		substitute(doc, escaped, overridden)
		return
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		values := escaped
		if !interpolatedPath(root.Content[i].Value) {
			values = raw
		}
		substitute(root.Content[i+1], values, overridden)
	}
}

func interpolatedPath(path string) bool {
	top, _, _ := strings.Cut(path, ".")
	return top != "configs" && top != "secrets"
}

func substitute(n *yaml.Node, values map[string]string, overridden map[string]bool) {
	if n.Kind == yaml.ScalarNode {
		n.Value = expandPlaceholders(followDomain(n.Value, overridden), values)
		return
	}
	for _, c := range n.Content {
		substitute(c, values, overridden)
	}
}

func expandPlaceholders(s string, values map[string]string) string {
	return placeholderPattern.ReplaceAllStringFunc(s, func(tok string) string {
		key := placeholderPattern.FindStringSubmatch(tok)[1]
		if v, ok := values[key]; ok {
			return v
		}
		return tok
	})
}

func (m Manifest) addDomains(doc *yaml.Node, domains map[string]string) error {
	if len(domains) == 0 {
		return nil
	}
	keys := make([]string, 0, len(domains))
	for svc, host := range domains {
		if !m.offersDomain(svc) {
			return fmt.Errorf("template %s does not offer a domain for service %q", m.ID, svc)
		}
		if !hostnamePattern.MatchString(host) {
			return fmt.Errorf("domain %q is not a valid hostname", host)
		}
		keys = append(keys, svc)
	}
	sort.Strings(keys)
	ext := &yaml.Node{Kind: yaml.MappingNode}
	for _, svc := range keys {
		ext.Content = append(ext.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: svc}, &yaml.Node{Kind: yaml.ScalarNode, Value: domains[svc]})
	}
	root := doc.Content[0]
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "x-levelrail-domains"}, ext)
	return nil
}

func (m Manifest) offersDomain(service string) bool {
	for _, d := range m.Domains {
		if d.Service == service {
			return true
		}
	}
	return false
}

// Template converts the manifest into a catalog entry; its Compose is the
// default render, so the generic one-click path keeps working.
func (m Manifest) Template() (Template, error) {
	body, err := m.Render(InstallInput{}, true)
	if err != nil {
		return Template{}, err
	}
	mm := m
	return Template{
		ID: m.ID, Name: m.Name, Slogan: m.Description, Description: m.Description, Category: m.Category, DocumentationURL: m.DocumentationURL,
		Compose: body, RecommendedMemoryBytes: m.RecommendedMemoryBytes, Manifest: &mm,
		Platforms: m.Platforms, RequiresGPU: m.RequiresGPU,
	}, nil
}

// FirstBootWait is the first-boot allowance in seconds: the manifest value
// lowered to ceiling, or 0 when the manifest declares none.
func (m Manifest) FirstBootWait(ceiling int) int {
	if m.FirstBootSeconds <= 0 {
		return 0
	}
	if ceiling > 0 && m.FirstBootSeconds > ceiling {
		return ceiling
	}
	return m.FirstBootSeconds
}
