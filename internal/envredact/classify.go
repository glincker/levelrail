// Package envredact decides which environment values are sensitive and
// masks them for every read surface. Consumers that need the real value
// (deploy, reconcile, step-up reveal) read the store directly.
package envredact

import (
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/envsensitive"
)

// Placeholder stands in for a sensitive value on every read surface. A
// write that sends it back for an existing key keeps the stored value.
const Placeholder = "••••••••"

// Reasons a value was classified sensitive or plain.
const (
	ReasonName     = "name"
	ReasonValue    = "value"
	ReasonOverride = "override"
	ReasonPublic   = "public"
)

const (
	previewMinLen  = 16
	previewSideLen = 4
)

// publicPrefixes are framework prefixes compiled into browser bundles, so
// their values are public by construction (publishable keys and URLs).
var publicPrefixes = []string{"NEXT_PUBLIC_", "VITE_", "REACT_APP_", "PUBLIC_", "NUXT_PUBLIC_", "EXPO_PUBLIC_", "GATSBY_"}

// secretOnlyPrefixes start keys no browser bundle should hold. Google and publishable keys
// are left out on purpose: those are meant to be public.
var secretOnlyPrefixes = []string{"sk_live_", "sk_test_", "rk_live_", "rk_test_", "whsec_", "ghp_", "gho_", "ghs_", "ghu_", "github_pat_", "glpat-", "xoxb-", "xoxp-"}

// secretDespitePublicName is the strict value check that a public prefix does not override.
func secretDespitePublicName(value string) bool {
	v := strings.TrimSpace(value)
	for _, p := range secretOnlyPrefixes {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	if strings.Contains(v, "-----BEGIN ") && strings.Contains(v, "PRIVATE KEY-----") {
		return true
	}
	if u, err := url.Parse(v); err == nil && u.User != nil {
		pw, ok := u.User.Password()
		return ok && pw != ""
	}
	return false
}

// IsPublicName reports whether key carries a browser-public framework prefix.
func IsPublicName(key string) bool {
	up := strings.ToUpper(key)
	for _, p := range publicPrefixes {
		if strings.HasPrefix(up, p) {
			return true
		}
	}
	return false
}

// SensitiveName reports whether key's name alone marks it sensitive.
func SensitiveName(key string) bool { return envsensitive.Name(key) }

// SensitiveValue reports whether value looks like key material on its own.
func SensitiveValue(key, value string) bool { return envsensitive.Value(key, value) }

// Classify reports whether key=value is sensitive and why. override, when
// non-nil, is the operator's explicit choice and always wins.
func Classify(key, value string, override *bool) (sensitive bool, reason string) {
	if override != nil {
		return *override, ReasonOverride
	}
	if IsPublicName(key) {
		if secretDespitePublicName(value) {
			return true, ReasonValue
		}
		return false, ReasonPublic
	}
	if SensitiveName(key) {
		return true, ReasonName
	}
	if SensitiveValue(key, value) {
		return true, ReasonValue
	}
	return false, ""
}
