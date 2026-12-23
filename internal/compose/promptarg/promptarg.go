// Package promptarg parses saved-template command placeholders. It imports
// nothing from the module so the reconciler can use it without pulling in compose.
package promptarg

import (
	"fmt"
	"regexp"
	"strings"
)

// Kind is the placeholder kind of a prompted command value, never generatable.
const Kind = "SECRET"

// TokenPattern is the SERVICE_ placeholder grammar shared with compose's magic vars.
const TokenPattern = `\$\{SERVICE_([A-Za-z0-9_]+?)(?::-([^}]*))?\}|\$SERVICE_([A-Za-z0-9_]+)` //nolint:gosec // a regexp, not a credential

// KeyPattern is the key shape a saved template gives a prompted command value.
const KeyPattern = `^[A-Z0-9_]+_(COMMAND|ENTRYPOINT)_SECRET_[0-9]+$`

var (
	tokenRe = regexp.MustCompile(TokenPattern)
	keyRe   = regexp.MustCompile(KeyPattern)
)

// Placeholder is one prompted command value found in an argv entry.
type Placeholder struct {
	Token string
	Key   string
}

// Find returns the prompted placeholders in entry, in encounter order.
func Find(entry string) []Placeholder {
	// ref: c69298b405ba
	var out []Placeholder
	for _, m := range tokenRe.FindAllStringSubmatch(entry, -1) {
		name := m[1]
		if name == "" {
			name = m[3]
		}
		kind, key, found := strings.Cut(name, "_")
		if !found || kind != Kind || !keyRe.MatchString(key) {
			continue
		}
		out = append(out, Placeholder{Token: m[0], Key: key})
	}
	return out
}

// Has reports whether entry still carries a saved-template placeholder.
func Has(entry string) bool { return len(Find(entry)) > 0 }

// SecretKey is the sealed per app key for a command placeholder, kept
// apart from env secret names so the two never collide.
func SecretKey(key string) string {
	return "prompted_arg_" + strings.ToLower(key)
}

// Substitute fills saved-template placeholders in one argv entry from
// lookup. The value lands in the container argv, as any command argument does.
func Substitute(entry string, lookup func(key string) (string, bool, error)) (string, error) {
	out := entry
	for _, v := range Find(entry) {
		val, ok, err := lookup(v.Key)
		if err != nil {
			return "", fmt.Errorf("resolve prompted value %q: %w", v.Key, err)
		}
		if !ok {
			return "", fmt.Errorf("prompted value %q is not set", v.Key)
		}
		out = strings.Replace(out, v.Token, val, 1)
	}
	return out, nil
}
