// Package diagbundle builds the redacted support zip shared by the CLI and the API.
// Every redaction rule lives here so the two entry points cannot drift apart.
package diagbundle

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Redacted replaces every secret value in a bundle.
const Redacted = "[redacted]"

// Words that mark a key or setting name as holding a secret; matched case-insensitively as substrings.
var sensitiveKeyWords = []string{"token", "secret", "password", "passwd", "key", "credential", "cookie", "authorization", "dsn", "webhook"}

var (
	privateKeyBlock = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|$)`)
	// The tail of a key whose BEGIN line was cut off by a line limit.
	privateKeyTail = regexp.MustCompile(`(?m)(?:^[ \t]*[A-Za-z0-9+/=]+\r?\n)*^[ \t]*-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	authHeader     = regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*)(?:\[?(?:bearer|basic|token|apikey)\s+)?[^\s",;']+`)
	bearerValue    = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{4,}`)
	// Runs to the last @ before the path, so a password holding @ leaves no tail.
	urlPassword  = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^:/\s@"']*:)[^\s/"']+(@)`)
	urlToken     = regexp.MustCompile(`(?i)(\bhttps?://)[^\s/:@"'\[]+(@)`)
	jsonSecret   = regexp.MustCompile(`(?i)("[A-Za-z0-9_.-]*(?:authorization|` + secretNames + `)[A-Za-z0-9_.-]*"\s*:\s*")(?:\\.|[^"\\])+(")`)
	secretAssign = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:` + secretNames + `)[A-Za-z0-9_.-]*)(\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s,;"']+)`)
	secretFlag   = regexp.MustCompile(`(?i)(--(?:[a-z0-9]+-)*(?:password|passwd|pass|token|secret|api-?key|access-key|secret-key)[ \t]+)(?:"[^"]*"|'[^']*'|[^\s"'-][^\s"']*)`)
)

const secretNames = `token|secret|passw(?:or)?d|_pwd|api[_-]?key|access[_-]?key|credential|private[_-]?key|master[_-]?key`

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

// RedactText masks private key blocks, Authorization headers, bearer values, URL credentials, secret flags and secret-looking assignments in free text.
func RedactText(s string) string {
	s = privateKeyBlock.ReplaceAllString(s, Redacted)
	s = privateKeyTail.ReplaceAllString(s, Redacted)
	s = authHeader.ReplaceAllString(s, "${1}"+Redacted)
	s = replaceSchemeValues(bearerValue, s, "${1} "+Redacted)
	s = urlPassword.ReplaceAllString(s, "${1}"+Redacted+"${2}")
	s = urlToken.ReplaceAllString(s, "${1}"+Redacted+"${2}")
	s = secretFlag.ReplaceAllString(s, "${1}"+Redacted)
	s = jsonSecret.ReplaceAllString(s, "${1}"+Redacted+"${2}")
	return secretAssign.ReplaceAllString(s, "${1}${2}"+Redacted)
}

// A private copy of secretmask.ReplaceSchemeValues: the CLI imports this package and stays stdlib only.
func replaceSchemeValues(re *regexp.Regexp, s, repl string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		if f := strings.Fields(m); len(f) == 2 {
			switch strings.ToLower(strings.Trim(f[1], ".,:;")) {
			case "auth", "authentication", "authorization":
				return m
			}
		}
		return re.ReplaceAllString(m, repl)
	})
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

// RedactEnv lists the names with one of the prefixes. A value is shown only when its name is in safe
// and does not look like a secret; every other set value reads as NotShown.
func RedactEnv(environ []string, safe map[string]bool, prefixes ...string) map[string]string {
	out := map[string]string{}
	for _, kv := range environ {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || !hasAnyPrefix(name, prefixes) {
			continue
		}
		switch {
		case val == "":
		case safe[name] && !IsSensitiveName(name):
			val = RedactText(val)
		default:
			val = NotShown
		}
		out[name] = val
	}
	return out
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
