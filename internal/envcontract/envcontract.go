// Package envcontract checks an app's effective env against its declared
// contract. It reports key names, kinds and reasons only: no value is ever
// returned, logged or placed in an error.
package envcontract

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Kind names why a key violates the contract.
type Kind string

// Violation kinds.
const (
	KindMissing               Kind = "missing"
	KindEmpty                 Kind = "empty"
	KindMalformed             Kind = "malformed"
	KindNotSecretButSensitive Kind = "not_secret_but_sensitive"
)

// Shapes a rule's Format may name. enum takes a list: "enum:a,b,c".
const (
	FormatNonEmpty = "nonempty"
	FormatURL      = "url"
	FormatPort     = "port"
	FormatInt      = "int"
	FormatBool     = "bool"
	FormatEnum     = "enum"
)

// Rule is one declared key.
type Rule struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Format   string `json:"format"`
	Secret   bool   `json:"secret"`
}

// Violation is one broken rule. Reason never contains a value.
type Violation struct {
	Key    string `json:"key"`
	Kind   Kind   `json:"kind"`
	Reason string `json:"reason"`
}

// Entry is one effective env key as the oracle sees it. The value stays
// private so a caller of Evaluate cannot get it back out.
type Entry struct {
	value  string
	opaque bool
	secret bool
}

// PlainEntry describes a literal value.
func PlainEntry(value string) Entry { return Entry{value: value} }

// OpaqueEntry describes a key whose value is resolved later (secret store,
// reference, vault): it counts as present and well formed.
func OpaqueEntry(secret bool) Entry { return Entry{opaque: true, secret: secret} }

// Env maps each effective env key to its entry.
type Env map[string]Entry

// ValidFormat reports whether f is a format Evaluate understands.
func ValidFormat(f string) error {
	switch name, list := splitFormat(f); name {
	case "", FormatNonEmpty, FormatURL, FormatPort, FormatInt, FormatBool:
		return nil
	case FormatEnum:
		if len(list) == 0 {
			return fmt.Errorf("enum needs at least one option, written enum:a,b")
		}
		return nil
	default:
		return fmt.Errorf("unknown format %q", name)
	}
}

// Evaluate returns the violations of rules against env, sorted by key.
func Evaluate(rules []Rule, env Env) []Violation {
	out := []Violation{}
	for _, r := range rules {
		e, ok := env[r.Key]
		if !ok {
			if r.Required {
				out = append(out, Violation{Key: r.Key, Kind: KindMissing, Reason: "required key is not set"})
			}
			continue
		}
		// Empty is checked first so a plain secret-rule key cannot be blanked without a violation.
		if r.Required && !e.opaque && strings.TrimSpace(e.value) == "" {
			out = append(out, Violation{Key: r.Key, Kind: KindEmpty, Reason: "required key has an empty value"})
			continue
		}
		if r.Secret && !e.secret {
			out = append(out, Violation{Key: r.Key, Kind: KindNotSecretButSensitive, Reason: "declared secret but stored as plain env"})
			continue
		}
		if e.opaque {
			continue
		}
		if strings.TrimSpace(e.value) == "" {
			if r.Required {
				out = append(out, Violation{Key: r.Key, Kind: KindEmpty, Reason: "required key has an empty value"})
			}
			continue
		}
		if why := shapeProblem(r.Format, e.value); why != "" {
			out = append(out, Violation{Key: r.Key, Kind: KindMalformed, Reason: why})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// PresenceOnly keeps the violations that say whether a key is set, dropping
// the ones that depend on what a value looks like.
func PresenceOnly(v []Violation) []Violation {
	out := make([]Violation, 0, len(v))
	for _, x := range v {
		if x.Kind == KindMissing || x.Kind == KindEmpty {
			out = append(out, x)
		}
	}
	return out
}

// Summary renders violations as one line of key names and reasons.
func Summary(v []Violation) string {
	parts := make([]string, 0, len(v))
	for _, x := range v {
		parts = append(parts, x.Key+" ("+string(x.Kind)+": "+x.Reason+")")
	}
	return strings.Join(parts, "; ")
}

func splitFormat(f string) (string, []string) {
	name, rest, _ := strings.Cut(strings.TrimSpace(f), ":")
	var list []string
	for _, o := range strings.Split(rest, ",") {
		if o = strings.TrimSpace(o); o != "" {
			list = append(list, o)
		}
	}
	return name, list
}

func shapeProblem(format, v string) string {
	name, list := splitFormat(format)
	switch name {
	case FormatURL:
		u, err := url.Parse(strings.TrimSpace(v))
		if err != nil || u.Scheme == "" || (u.Host == "" && u.Opaque == "") {
			return "value is not a URL with a scheme and host"
		}
	case FormatPort:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err != nil || n < 1 || n > 65535 {
			return "value is not a port from 1 to 65535"
		}
	case FormatInt:
		if _, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err != nil {
			return "value is not an integer"
		}
	case FormatBool:
		if _, err := strconv.ParseBool(strings.TrimSpace(v)); err != nil {
			return "value is not a boolean"
		}
	case FormatEnum:
		for _, o := range list {
			if o == strings.TrimSpace(v) {
				return ""
			}
		}
		return "value is not one of the allowed options: " + strings.Join(list, ", ")
	}
	return ""
}
