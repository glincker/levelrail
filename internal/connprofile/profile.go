// Package connprofile holds the portable connection profile type, its secret
// free validation, and the signed and sealed bundle formats.
package connprofile

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Provider references a profile may carry.
const (
	ProviderSSH       = "ssh"
	ProviderHostinger = "hostinger"
	ProviderOracle    = "oracle"
	ProviderAWS       = "aws"
)

// DefaultPort is the SSH port used when a profile leaves it out.
const DefaultPort = 22

// Field limits are shape rules, not tunables.
const (
	maxLabels     = 32
	maxLabelValue = 128
)

// Profile is the portable spec of one machine or provider account. It never
// holds a secret value, only the name of the credential to use.
type Profile struct {
	Name           string            `json:"name"`
	Host           string            `json:"host,omitempty"`
	Port           int               `json:"port,omitempty"`
	User           string            `json:"user,omitempty"`
	HostKey        string            `json:"hostKeyFingerprint,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
	Provider       string            `json:"provider"`
	AccountID      string            `json:"accountId,omitempty"`
	MachineID      string            `json:"machineId,omitempty"`
	CredentialName string            `json:"credentialName,omitempty"`
}

// ErrSecretShaped marks a field that looks like a secret value.
var ErrSecretShaped = errors.New("connprofile: field looks like a secret value")

var (
	nameRe      = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	hostRe      = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9.:_-]{0,252}$`)
	userRe      = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	fingerprint = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	credNameRe  = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
	labelKeyRe  = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,62}$`)
	idRe        = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,252}$`)
	// ocidRe exempts a machineId from the long-run checks, since an OCID is a long opaque id.
	// The detector is a heuristic: it can miss short or oddly shaped secrets.
	ocidRe       = lazyre.New(`^ocid1\.[a-z0-9_]+\.[a-z0-9]+\.[a-z0-9-]*\.[a-z0-9]{20,100}$`)
	pemRe        = regexp.MustCompile(`(?i)-----\s*BEGIN`)
	assignRe     = regexp.MustCompile(`(?i)(pass(word|wd|phrase)?|pwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)\s*[=:]\s*\S`)
	vendorTokRe  = regexp.MustCompile(`(?i)\b(ghp|gho|ghs|github_pat|glpat|xox[abp]|sk|akia|asia|aiza)[-_A-Za-z0-9]{16,}`)
	longBase64Re = regexp.MustCompile(`[A-Za-z0-9+/_=]{40,}`)
	longHexRe    = regexp.MustCompile(`[A-Fa-f0-9]{32,}`)
)

// LooksSecret reports whether s resembles a private key block, a password
// assignment, a vendor token or a long key-like run of characters.
func LooksSecret(s string) bool {
	// ref: ca7b525eb76a
	if pemRe.MatchString(s) || assignRe.MatchString(s) || vendorTokRe.MatchString(s) {
		return true
	}
	return longBase64Re.MatchString(s) || longHexRe.MatchString(s)
}

func checkSecretFree(field, v string) error {
	if v != "" && LooksSecret(v) {
		return fmt.Errorf("%w: %s", ErrSecretShaped, field)
	}
	return nil
}

// Validate normalizes the profile in place and rejects bad shapes and anything
// secret shaped in any field. The fingerprint and OCID machine ids are checked
// by their own strict shapes instead of the generic detector.
func (p *Profile) Validate() error {
	p.Name = strings.TrimSpace(p.Name)
	p.Host = strings.TrimSpace(p.Host)
	p.User = strings.TrimSpace(p.User)
	p.HostKey = strings.TrimSpace(p.HostKey)
	p.Provider = strings.ToLower(strings.TrimSpace(p.Provider))
	if p.Provider == "" {
		p.Provider = ProviderSSH
	}
	fields := []struct{ name, v string }{
		{"name", p.Name}, {"host", p.Host}, {"user", p.User}, {"accountId", p.AccountID},
		{"credentialName", p.CredentialName}, {"provider", p.Provider},
	}
	for _, f := range fields {
		if err := checkSecretFree(f.name, f.v); err != nil {
			return err
		}
	}
	if !ocidRe.MatchString(p.MachineID) {
		if err := checkSecretFree("machineId", p.MachineID); err != nil {
			return err
		}
	}
	if !nameRe.MatchString(p.Name) {
		return errors.New("name must be 1 to 128 letters, digits, dot, underscore or dash")
	}
	switch p.Provider {
	case ProviderSSH, ProviderHostinger, ProviderOracle, ProviderAWS:
	default:
		return errors.New("provider must be ssh, hostinger, oracle or aws")
	}
	if p.Port == 0 {
		p.Port = DefaultPort
	}
	if p.Port < 1 || p.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if p.Host == "" && p.Provider == ProviderSSH {
		return errors.New("host is required for an ssh profile")
	}
	if p.Host != "" && !hostRe.MatchString(p.Host) {
		return errors.New("host is not a valid host name or address")
	}
	if p.User != "" && !userRe.MatchString(p.User) {
		return errors.New("user is not a valid account name")
	}
	if p.HostKey != "" && !fingerprint.MatchString(p.HostKey) {
		return errors.New("hostKeyFingerprint must look like SHA256:<43 base64 characters>")
	}
	for _, id := range []struct{ name, v string }{{"accountId", p.AccountID}, {"machineId", p.MachineID}} {
		if id.v != "" && !idRe.MatchString(id.v) {
			return fmt.Errorf("%s has characters that are not allowed", id.name)
		}
	}
	if p.CredentialName != "" && !credNameRe.MatchString(p.CredentialName) {
		return errors.New("credentialName must be a secret name, not a value")
	}
	return validateLabels(p.Labels)
}

func validateLabels(labels map[string]string) error {
	if len(labels) > maxLabels {
		return fmt.Errorf("at most %d labels are allowed", maxLabels)
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := labels[k]
		if !labelKeyRe.MatchString(k) || len(v) > maxLabelValue || strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("label %q is not valid", k)
		}
		if err := checkSecretFree("label "+k, k); err != nil {
			return err
		}
		if err := checkSecretFree("label "+k, v); err != nil {
			return err
		}
	}
	return nil
}
