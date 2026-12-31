package plugin

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
)

// KindCloudProvider is a plugin that creates and deletes servers at a cloud.
const KindCloudProvider = "cloud_provider"

// CloudProviderContractVersion is the newest cloud_provider contract this host speaks.
// Contract 2 adds the optional readiness RPCs. Contract 1 plugins keep working.
const CloudProviderContractVersion = 2

// ReadinessContractVersion is the first contract that may declare readiness.
const ReadinessContractVersion = 2

const maxCredentialFields = 12

var credentialNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// CredentialField is one input an operator supplies for a cloud provider.
type CredentialField struct {
	Name        string `yaml:"name" json:"name"`
	Label       string `yaml:"label" json:"label"`
	Secret      bool   `yaml:"secret" json:"secret"`
	Required    bool   `yaml:"required" json:"required"`
	Placeholder string `yaml:"placeholder" json:"placeholder"`
	Hint        string `yaml:"hint" json:"hint,omitempty"`
}

// validateCredentialFields checks one list of fields and trims names in place.
func validateCredentialFields(where string, fields []CredentialField) error {
	if len(fields) > maxCredentialFields {
		return invalid("at most %d %s", maxCredentialFields, where)
	}
	seen := map[string]bool{}
	for i := range fields {
		f := &fields[i]
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" || !credentialNamePattern.MatchString(f.Name) {
			return invalid("credential field name %q must be 1 to 40 lowercase letters, digits or underscores", f.Name)
		}
		if f.Name == ReservedCredentialModeKey {
			return invalid("credential field name %q is reserved for the connect mode", f.Name)
		}
		if seen[f.Name] {
			return invalid("credential field %q is listed twice", f.Name)
		}
		seen[f.Name] = true
		if len(f.Label) > 80 || len(f.Placeholder) > 120 {
			return invalid("credential field %q label or placeholder is too long", f.Name)
		}
		if len(f.Hint) > maxCredentialHint || hasHiddenChars(f.Hint) {
			return invalid("credential field %q hint must be plain text of %d characters at most", f.Name, maxCredentialHint)
		}
	}
	return nil
}

// ContractVersionError means the manifest asks for a newer contract than this host speaks.
type ContractVersionError struct{ Got, Max int }

func (e *ContractVersionError) Error() string {
	// ref: 52ec9c51ef44
	return fmt.Sprintf("plugin: contract_version %d is newer than this host speaks (%d), upgrade Levelrail", e.Got, e.Max)
}

// Unwrap lets callers treat it as an operator-fixable invalid request.
func (e *ContractVersionError) Unwrap() error { return &InvalidError{Msg: e.Error()} }

// validateCloudProvider holds the rules specific to the cloud_provider kind.
// Egress mode is a host setting, checked at install by admitKind.
func (m *Manifest) validateCloudProvider() error {
	if m.Kind != KindCloudProvider {
		if len(m.CredentialFields) > 0 || len(m.CredentialModes) > 0 || m.ContractVersion != 0 || m.Summary != "" || m.Links != (ProviderLinks{}) || len(m.Scopes) > 0 || len(m.LinkDomains) > 0 || (m.Readiness.PrepareAccount || len(m.Readiness.Capabilities) > 0) {
			return invalid("credential_fields, credential_modes, contract_version, summary, links, scopes and link_domains and readiness need kind %s", KindCloudProvider)
		}
		return nil
	}
	if m.ContractVersion < 1 {
		return invalid("a %s plugin must declare contract_version", KindCloudProvider)
	}
	if m.ContractVersion > CloudProviderContractVersion {
		return &ContractVersionError{Got: m.ContractVersion, Max: CloudProviderContractVersion}
	}
	if (m.Readiness.PrepareAccount || len(m.Readiness.Capabilities) > 0) && m.ContractVersion < ReadinessContractVersion {
		return invalid("readiness needs contract_version %d or newer", ReadinessContractVersion)
	}
	if len(m.OutboundHosts) == 0 {
		return invalid("a %s plugin must declare at least one outbound host", KindCloudProvider)
	}
	if len(m.OutboundHostsFromConfig) > 0 {
		return invalid("%s plugins cannot derive hosts from config", KindCloudProvider)
	}
	for _, h := range m.OutboundHosts {
		if err := CheckCloudHost(h); err != nil {
			return err
		}
	}
	if len(m.CredentialFields) > 0 && len(m.CredentialModes) > 0 {
		return invalid("declare credential_fields or credential_modes, not both")
	}
	if err := validateCredentialFields("credential_fields", m.CredentialFields); err != nil {
		return err
	}
	linkHosts, err := m.linkHosts()
	if err != nil {
		return err
	}
	if err := validateCredentialModes(m.CredentialModes, linkHosts); err != nil {
		return err
	}
	if m.CredentialFields == nil {
		m.CredentialFields = []CredentialField{}
	}
	return validateProviderDisplay(m.Summary, m.Links, m.Scopes, linkHosts)
}

// linkHosts is the egress hosts plus link_domains, used only to judge link targets.
func (m *Manifest) linkHosts() ([]string, error) {
	if len(m.LinkDomains) > maxLinkDomains {
		return nil, invalid("at most %d link_domains", maxLinkDomains)
	}
	out := append([]string{}, m.OutboundHosts...)
	for i, d := range m.LinkDomains {
		d = strings.ToLower(strings.TrimSpace(d))
		if !hostPattern().MatchString(d) || strings.Count(d, ".") != 1 || isSharedSuffix(d) {
			return nil, invalid("link_domain %q must be a registrable domain such as example.com", d)
		}
		m.LinkDomains[i] = d
		out = append(out, d)
	}
	return out, nil
}

// checkCloudHosts refuses wildcards, which the proxy allow list never matches.
func (m *Manifest) checkCloudHosts(raw []string) error {
	if m.Kind != KindCloudProvider {
		return nil
	}
	for _, h := range raw {
		if strings.Contains(h, "*") {
			return invalid("outbound host %q: wildcards are refused for %s, list each host", h, KindCloudProvider)
		}
	}
	return nil
}

// SetReservedCloudIDs names provider ids a cloud_provider plugin cannot install
// under. The host passes its built in provider ids so a plugin never shadows one.
func (m *Manager) SetReservedCloudIDs(ids []string) {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	m.reservedCloud.Store(&set)
}

// admitKind applies the host-side gates for kinds that need them: the
// experimental plugins flag and proxy egress mode.
func (m *Manager) admitKind(man Manifest) error {
	if man.Kind != KindCloudProvider {
		return nil
	}
	if set := m.reservedCloud.Load(); set != nil {
		if _, taken := (*set)[man.Name]; taken {
			return invalid("%q is a built in provider id, choose another plugin name", man.Name)
		}
	}
	if !experimental.Enabled(experimental.Plugins) {
		return invalid("%s plugins need the experimental plugins feature on", KindCloudProvider)
	}
	if m.EgressMode() != EgressProxy {
		return invalid("%s plugins need egress mode proxy, open egress is refused", KindCloudProvider)
	}
	return nil
}
