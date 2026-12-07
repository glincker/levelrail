// Package diagbundle builds the redacted support zip shared by the CLI and the API.
// Every redaction rule lives here so the two entry points cannot drift apart.
package diagbundle

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// Redacted replaces every secret value in a bundle.
const Redacted = "[redacted]"

// Words that mark a key or setting name as holding a secret; matched case-insensitively as substrings.
var sensitiveKeyWords = []string{"token", "secret", "password", "passwd", "key", "credential", "cookie", "authorization", "dsn", "webhook"}

var (
	privateKeyBlock = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|$)`)
	authHeader      = regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*)(?:(?:bearer|basic|token)\s+)?[^\s",;']+`)
	bearerValue     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{4,}`)
	urlPassword     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^:/\s@"']*:)[^@\s/"']+(@)`)
	secretAssign    = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:token|secret|passw(?:or)?d|api[_-]?key|credential|private[_-]?key|master[_-]?key)[A-Za-z0-9_.-]*)(\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s,;"']+)`)
)

// IsSensitiveName reports whether a key or setting name looks like it holds a secret.
func IsSensitiveName(name string) bool {
	// ref: 4702611ee26d
	n := strings.ToLower(name)
	for _, w := range sensitiveKeyWords {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// RedactText masks private key blocks, Authorization headers, bearer values, passwords inside URLs and secret-looking assignments in free text.
func RedactText(s string) string {
	s = privateKeyBlock.ReplaceAllString(s, Redacted)
	s = authHeader.ReplaceAllString(s, "${1}"+Redacted)
	s = bearerValue.ReplaceAllString(s, "${1} "+Redacted)
	s = urlPassword.ReplaceAllString(s, "${1}"+Redacted+"${2}")
	return secretAssign.ReplaceAllString(s, "${1}${2}"+Redacted)
}

// RedactTree masks secret-looking keys, the value and default of a sensitive runtime setting, free-text secrets, and any literal copy of the caller's own token.
func RedactTree(v any, token string) any {
	switch t := v.(type) {
	case map[string]any:
		settingKey, _ := t["key"].(string)
		settingSecret := settingKey != "" && IsSensitiveName(settingKey)
		out := make(map[string]any, len(t))
		for k, val := range t {
			if IsSensitiveName(k) && k != "key" && !isEmpty(val) || settingSecret && (k == "value" || k == "default") && !isEmpty(val) {
				out[k] = Redacted
				continue
			}
			out[k] = RedactTree(val, token)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = RedactTree(val, token)
		}
		return out
	case string:
		if token != "" {
			t = strings.ReplaceAll(t, token, Redacted)
		}
		return RedactText(t)
	}
	return v
}

// RedactEnv keeps only names with one of the prefixes and masks every secret-looking value. Names in
// sensitive (env names of sensitive runtime settings) are masked too, and any *_URL value is cut to scheme and host.
func RedactEnv(environ []string, sensitive map[string]bool, prefixes ...string) map[string]string {
	out := map[string]string{}
	for _, kv := range environ {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || !hasAnyPrefix(name, prefixes) {
			continue
		}
		switch {
		case IsSensitiveName(name) || sensitive[name]:
			if val != "" {
				val = Redacted
			}
		case strings.HasSuffix(strings.ToUpper(name), "_URL"):
			val = hostOnly(val)
		default:
			val = RedactText(val)
		}
		out[name] = val
	}
	return out
}

// hostOnly keeps scheme and host of a URL; paths and queries often carry tokens.
func hostOnly(raw string) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return Redacted
	}
	return u.Scheme + "://" + u.Host
}

// ScrubNodes drops the address and certificate fingerprint of every node, so a shared bundle does not map the fleet.
func ScrubNodes(v any) (any, error) {
	tree, err := toTree(v)
	if err != nil {
		return nil, err
	}
	list, ok := tree.([]any)
	if !ok {
		return tree, nil
	}
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			for _, k := range []string{"address", "mesh_address", "cert_fingerprint"} {
				delete(m, k)
			}
		}
	}
	return list, nil
}

func hasAnyPrefix(name string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func isEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	}
	return false
}

// toTree round-trips any value through JSON so redaction sees plain maps and slices.
func toTree(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	return tree, nil
}
