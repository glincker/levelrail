package plugin

import (
	"regexp"
	"strings"
)

const (
	// ReservedCredentialModeKey is the credential JSON key that carries the chosen mode id to the plugin.
	ReservedCredentialModeKey = "mode"
	// DefaultCredentialModeID names the one implicit mode of a manifest that only lists credential_fields.
	DefaultCredentialModeID = "default"

	maxCredentialModes   = 4
	maxCredentialHint    = 120
	maxCredentialModeLbl = 60
)

var credentialModeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// CredentialMode is one way to connect a provider, with the fields that way needs.
type CredentialMode struct {
	ID          string            `yaml:"id" json:"id"`
	Label       string            `yaml:"label" json:"label"`
	Summary     string            `yaml:"summary" json:"summary"`
	Recommended bool              `yaml:"recommended" json:"recommended"`
	DocsURL     string            `yaml:"docs_url" json:"docs_url,omitempty"`
	Fields      []CredentialField `yaml:"fields" json:"fields"`
}

// EffectiveCredentialModes returns the declared modes, or one implicit default mode
// when only credential_fields exist. It never changes the manifest.
func (m Manifest) EffectiveCredentialModes() []CredentialMode {
	// ref: b69a892112d7
	if len(m.CredentialModes) > 0 {
		out := make([]CredentialMode, len(m.CredentialModes))
		copy(out, m.CredentialModes)
		for i := range out {
			if out[i].Fields == nil {
				out[i].Fields = []CredentialField{}
			}
		}
		return out
	}
	if len(m.CredentialFields) > 0 {
		return []CredentialMode{{ID: DefaultCredentialModeID, Label: "Default", Recommended: true, Fields: m.CredentialFields}}
	}
	return []CredentialMode{}
}

// PickCredentialMode resolves the requested mode id. An empty id selects the only mode
// or the recommended one; ok is false when none applies.
func PickCredentialMode(modes []CredentialMode, id string) (CredentialMode, bool) {
	if id != "" {
		for _, m := range modes {
			if m.ID == id {
				return m, true
			}
		}
		return CredentialMode{}, false
	}
	if len(modes) == 1 {
		return modes[0], true
	}
	for _, m := range modes {
		if m.Recommended {
			return m, true
		}
	}
	return CredentialMode{}, false
}

func validateCredentialModes(modes []CredentialMode, hosts []string) error {
	if len(modes) == 0 {
		return nil
	}
	if len(modes) > maxCredentialModes {
		return invalid("at most %d credential_modes", maxCredentialModes)
	}
	seen, recommended := map[string]bool{}, 0
	for i := range modes {
		md := &modes[i]
		md.ID = strings.TrimSpace(md.ID)
		if !credentialModeIDPattern.MatchString(md.ID) {
			return invalid("credential mode id %q must be 1 to 32 lowercase letters, digits or hyphens", md.ID)
		}
		if seen[md.ID] {
			return invalid("credential mode %q is listed twice", md.ID)
		}
		seen[md.ID] = true
		if strings.TrimSpace(md.Label) == "" || len(md.Label) > maxCredentialModeLbl || hasHiddenChars(md.Label) {
			return invalid("credential mode %q label must be plain text of 1 to %d characters", md.ID, maxCredentialModeLbl)
		}
		if len(md.Summary) > maxProviderSummary || hasHiddenChars(md.Summary) {
			return invalid("credential mode %q summary must be plain text of %d characters at most", md.ID, maxProviderSummary)
		}
		if md.Recommended {
			recommended++
		}
		if err := checkHTTPSLink("credential mode "+md.ID+" docs_url", md.DocsURL, hosts); err != nil {
			return err
		}
		if err := validateCredentialFields("credential mode "+md.ID+" fields", md.Fields); err != nil {
			return err
		}
	}
	if recommended > 1 {
		return invalid("at most one credential mode can be recommended")
	}
	return nil
}
