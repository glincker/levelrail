// Package brand provides the branding indirection layer this project
// requires: no product name is ever hardcoded in source.
package brand

import (
	_ "embed"
	"fmt"
	"os"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed defaults.yaml
var defaultsYAML []byte

// Brand holds every user-visible identity string for the running binary.
// Nothing outside this package should reference a product name directly.
type Brand struct {
	Name       string `yaml:"name"`
	ShortName  string `yaml:"short_name"`
	BinaryName string `yaml:"binary_name"`
	// CLIBinaryName is the client binary; empty derives it from BinaryName.
	CLIBinaryName string `yaml:"cli_binary_name"`
	// CLIShortName is the short client command shown to users; empty means CLIBinaryName.
	CLIShortName string `yaml:"cli_short_name"`
	Domain       string `yaml:"domain"`
	SupportURL   string `yaml:"support_url"`
	// SupportEmail is a direct contact address, distinct from SupportURL
	// (typically a GitHub issue tracker). Optional, same "empty means
	// don't render the link" rule as the other contact fields.
	SupportEmail string `yaml:"support_email"`
	PrimaryColor string `yaml:"primary_color"`
	// PrimaryColorDark is the dark-mode variant of PrimaryColor. Optional:
	// falls back to PrimaryColor itself when empty, same "empty means use
	// the other value" pattern as the other optional fields here.
	PrimaryColorDark string `yaml:"primary_color_dark"`
	LogoSVG          string `yaml:"logo_svg"`
	DocsURL          string `yaml:"docs_url"`
	// DiscussionsURL is the "ask the community" destination (a GitHub
	// Discussions board or equivalent). Optional, same "empty means
	// don't render the link" rule as DocsURL and SupportURL.
	DiscussionsURL string `yaml:"discussions_url"`
	// RepoURL is the source repository root (e.g. for a doc page's "View
	// on GitHub" link, source.go/gh, or a hosted git server for a fork).
	// Same "empty means don't render the link" rule as DocsURL.
	RepoURL string `yaml:"repo_url"`
}

const envPrefix = "APP_BRAND_"

// Load reads brand.yaml from path, then applies APP_BRAND_* environment
// overrides on top. Env vars win over the file so a deployment can be
// rebranded without a rebuild. The prefix is deliberately generic rather
// than tied to the current name, matching the same rebrandability rule
// this package exists to enforce.
func Load(path string) (*Brand, error) {
	// path is operator-supplied at binary startup (a fixed config location,
	// not attacker-controlled request input), so the usual path-traversal
	// concern gosec flags here does not apply.
	data, err := os.ReadFile(path) //nolint:gosec // caller-controlled startup config path, not user input

	if err != nil {
		return nil, fmt.Errorf("brand: read %s: %w", path, err)
	}

	var b Brand
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("brand: parse %s: %w", path, err)
	}

	b.applyVisualDefaults()
	b.applyEnvOverrides()
	b.applyClientNames()

	if b.PrimaryColorDark == "" {
		b.PrimaryColorDark = b.PrimaryColor
	}

	if err := b.validate(); err != nil {
		return nil, fmt.Errorf("brand: %w", err)
	}

	return &b, nil
}

// LoadEmbedded is Load for the compiled-in defaults, for a run with no brand file on disk.
func LoadEmbedded() (*Brand, error) {
	var b Brand
	if err := yaml.Unmarshal(defaultsYAML, &b); err != nil {
		return nil, fmt.Errorf("brand: parse embedded defaults: %w", err)
	}
	b.applyEnvOverrides()
	b.applyClientNames()
	if b.PrimaryColorDark == "" {
		b.PrimaryColorDark = b.PrimaryColor
	}
	if err := b.validate(); err != nil {
		return nil, fmt.Errorf("brand: %w", err)
	}
	return &b, nil
}

// applyVisualDefaults fills an empty logo, colors and repository from the embedded default
// brand, only while the name is still the default one: a rebranded deployment
// must never inherit another identity's mark.
func (b *Brand) applyVisualDefaults() {
	var def Brand
	if err := yaml.Unmarshal(defaultsYAML, &def); err != nil || def.Name == "" || b.Name != def.Name {
		return
	}
	if b.LogoSVG == "" {
		b.LogoSVG = def.LogoSVG
	}
	if b.RepoURL == "" {
		b.RepoURL = def.RepoURL
	}
	if b.PrimaryColor == "" {
		b.PrimaryColor = def.PrimaryColor
		if b.PrimaryColorDark == "" {
			b.PrimaryColorDark = def.PrimaryColorDark
		}
	}
}

func (b *Brand) applyEnvOverrides() {
	override(&b.Name, envPrefix+"NAME")
	override(&b.ShortName, envPrefix+"SHORT_NAME")
	fileBinary := b.BinaryName
	override(&b.BinaryName, envPrefix+"BINARY_NAME")
	if b.BinaryName != fileBinary {
		// A renamed server must not keep the file's client names.
		b.CLIBinaryName, b.CLIShortName = "", ""
	}
	override(&b.CLIBinaryName, envPrefix+"CLI_BINARY_NAME")
	override(&b.CLIShortName, envPrefix+"CLI_SHORT_NAME")
	override(&b.Domain, envPrefix+"DOMAIN")
	override(&b.SupportURL, envPrefix+"SUPPORT_URL")
	override(&b.SupportEmail, envPrefix+"SUPPORT_EMAIL")
	override(&b.PrimaryColor, envPrefix+"PRIMARY_COLOR")
	override(&b.PrimaryColorDark, envPrefix+"PRIMARY_COLOR_DARK")
	override(&b.LogoSVG, envPrefix+"LOGO_SVG")
	override(&b.DocsURL, envPrefix+"DOCS_URL")
	override(&b.DiscussionsURL, envPrefix+"DISCUSSIONS_URL")
	override(&b.RepoURL, envPrefix+"REPO_URL")
}

func (b *Brand) applyClientNames() {
	if b.CLIBinaryName == "" && b.BinaryName != "" {
		b.CLIBinaryName = b.BinaryName + "-cli"
	}
	var def Brand
	if b.CLIShortName == "" && yaml.Unmarshal(defaultsYAML, &def) == nil && b.BinaryName == def.BinaryName {
		b.CLIShortName = def.CLIShortName
	}
	if b.CLIShortName == "" {
		b.CLIShortName = b.CLIBinaryName
	}
}

// ClientCommand is the client command to show users, never the server binary.
func (b *Brand) ClientCommand() string {
	switch {
	case b.CLIShortName != "":
		return b.CLIShortName
	case b.CLIBinaryName != "":
		return b.CLIBinaryName
	}
	return b.BinaryName + "-cli"
}

var defaultClient = sync.OnceValue(func() string {
	b, err := LoadEmbedded()
	if err != nil {
		return "cli"
	}
	return b.ClientCommand()
})

// DefaultClientCommand serves packages that are not handed a loaded Brand.
func DefaultClientCommand() string { return defaultClient() }

// DefaultSecretFilesDir is the host directory secret files are staged in when none is configured.
func DefaultSecretFilesDir() string {
	short := "app"
	if b, err := LoadEmbedded(); err == nil {
		short = strings.ToLower(b.ShortName)
	}
	return "/var/lib/" + short + "-secrets"
}

func override(field *string, envVar string) {
	if v, ok := os.LookupEnv(envVar); ok && v != "" {
		*field = v
	}
}

func (b *Brand) validate() error {
	if b.Name == "" {
		return fmt.Errorf("name is required")
	}
	if b.BinaryName == "" {
		return fmt.Errorf("binary_name is required")
	}
	return nil
}

// RuleCommentPrefix returns the host firewall rule comment tag, the lowercased ShortName plus a colon.
func (b *Brand) RuleCommentPrefix() string {
	return strings.ToLower(b.ShortName) + ":"
}

// AgentName returns the node agent's unit, container and path stem, the lowercased ShortName plus "-agent".
func (b *Brand) AgentName() string {
	return strings.ToLower(b.ShortName) + "-agent"
}

// MigrateName returns the read-only migration agent's binary and unit stem, the lowercased ShortName plus "-migrate".
func (b *Brand) MigrateName() string {
	return strings.ToLower(b.ShortName) + "-migrate"
}

// RepoSlug returns the lowercased "owner/name" parsed from RepoURL, or "" if it has no such path.
func (b *Brand) RepoSlug() string {
	if b == nil {
		return ""
	}
	rest := b.RepoURL
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 3 || parts[1] == "" || parts[2] == "" {
		return ""
	}
	return strings.ToLower(parts[1] + "/" + strings.TrimSuffix(parts[2], ".git"))
}
