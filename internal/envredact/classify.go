// Package envredact decides which environment values are sensitive and
// masks them for every read surface. Consumers that need the real value
// (deploy, reconcile, step-up reveal) read the store directly.
package envredact

import (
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
