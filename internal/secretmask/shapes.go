package secretmask

import (
	"regexp"
	"strings"
)

// Shape ids of well known key formats the control plane may not store itself.
const (
	ShapeAWSAccessKey   = "aws_access_key_id"
	ShapeGitHubToken    = "github_token"
	ShapeGitLabToken    = "gitlab_token"
	ShapeGoogleAPIKey   = "google_api_key"
	ShapeNPMToken       = "npm_token"
	ShapePrivateKey     = "private_key"
	ShapeSendGridKey    = "sendgrid_key"
	ShapeSlackToken     = "slack_token"
	ShapeStripeLiveKey  = "stripe_live_key"
	privateKeyBegin     = "-----BEGIN "
	privateKeyEnd       = "PRIVATE KEY-----"
	privateKeyLabelSpan = 32
)

type keyShape struct {
	id, prefix string
	// body is what may follow the prefix; the run must be min to max bytes, max 0 for unbounded.
	body     func(byte) bool
	min, max int
}

func isUpperDigit(c byte) bool { return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' }
func isAlnum(c byte) bool      { return isUpperDigit(c) || c >= 'a' && c <= 'z' }
func isWord(c byte) bool       { return isAlnum(c) || c == '_' }
func isURLSafe(c byte) bool    { return isWord(c) || c == '-' }
func isDotted(c byte) bool     { return isURLSafe(c) || c == '.' }
func isDashed(c byte) bool     { return isAlnum(c) || c == '-' }

var keyShapes = []keyShape{
	{ShapeAWSAccessKey, "AKIA", isUpperDigit, 16, 16},
	{ShapeAWSAccessKey, "ASIA", isUpperDigit, 16, 16},
	{ShapeGitHubToken, "ghp_", isAlnum, 36, 0},
	{ShapeGitHubToken, "gho_", isAlnum, 36, 0},
	{ShapeGitHubToken, "ghs_", isAlnum, 36, 0},
	{ShapeGitHubToken, "ghu_", isAlnum, 36, 0},
	{ShapeGitHubToken, "github_pat_", isWord, 60, 0},
	{ShapeGitLabToken, "glpat-", isURLSafe, 20, 0},
	{ShapeGoogleAPIKey, "AIza", isURLSafe, 35, 35},
	{ShapeNPMToken, "npm_", isAlnum, 36, 36},
	{ShapeSendGridKey, "SG.", isDotted, 66, 66},
	{ShapeSlackToken, "xoxb-", isDashed, 24, 0},
	{ShapeSlackToken, "xoxp-", isDashed, 24, 0},
	{ShapeStripeLiveKey, "sk_live_", isAlnum, 24, 0},
	{ShapeStripeLiveKey, "rk_live_", isAlnum, 24, 0},
}

// DetectShapes returns the ids of key shapes found in the first maxBytes of s. It never returns matched text.
func DetectShapes(s string, maxBytes int) []string {
	// ref: 10a0307865f5
	if maxBytes >= 0 && len(s) > maxBytes {
		s = s[:maxBytes]
	}
	var out []string
	for _, sh := range keyShapes {
		if (len(out) == 0 || out[len(out)-1] != sh.id) && sh.in(s) {
			out = append(out, sh.id)
		}
	}
	if hasPrivateKeyHeader(s) {
		out = append(out, ShapePrivateKey)
	}
	return out
}

func (sh keyShape) in(s string) bool {
	for from := 0; ; {
		i := strings.Index(s[from:], sh.prefix)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(sh.prefix)
		for end < len(s) && sh.body(s[end]) {
			end++
		}
		n := end - start - len(sh.prefix)
		if (start == 0 || !isWord(s[start-1])) && n >= sh.min && (sh.max == 0 || n <= sh.max) {
			return true
		}
		from = end
	}
}

func hasPrivateKeyHeader(s string) bool {
	i := strings.Index(s, privateKeyBegin)
	if i < 0 {
		return false
	}
	rest := s[i+len(privateKeyBegin):]
	if len(rest) > privateKeyLabelSpan {
		rest = rest[:privateKeyLabelSpan]
	}
	return strings.Contains(rest, privateKeyEnd)
}

// ReplaceSchemeValues applies re to each Bearer or Basic match in s, keeping
// prose such as "no basic auth credentials" readable.
func ReplaceSchemeValues(re *regexp.Regexp, s, repl string) string {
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

// TextRedacted replaces each secret RedactText finds.
const TextRedacted = "[redacted]"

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

// RedactText masks private key blocks, Authorization headers, bearer values, URL credentials, secret flags and secret-looking assignments in free text.
func RedactText(s string) string {
	s = privateKeyBlock.ReplaceAllString(s, TextRedacted)
	s = privateKeyTail.ReplaceAllString(s, TextRedacted)
	s = authHeader.ReplaceAllString(s, "${1}"+TextRedacted)
	s = ReplaceSchemeValues(bearerValue, s, "${1} "+TextRedacted)
	s = urlPassword.ReplaceAllString(s, "${1}"+TextRedacted+"${2}")
	s = urlToken.ReplaceAllString(s, "${1}"+TextRedacted+"${2}")
	s = secretFlag.ReplaceAllString(s, "${1}"+TextRedacted)
	s = jsonSecret.ReplaceAllString(s, "${1}"+TextRedacted+"${2}")
	return redactAssignments(s)
}

// The first word of an OS error after "/path/secrets: " ("permission denied"). Any other word may be a value.
var pathErrorWords = map[string]bool{
	"permission": true, "operation": true, "denied": true, "no": true, "not": true, "is": true,
	"read-only": true, "file": true, "too": true, "device": true, "directory": true,
	"invalid": true, "input/output": true, "stale": true, "structure": true,
}

func redactAssignments(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range secretAssign.FindAllStringSubmatchIndex(s, -1) {
		isPath := m[2] > 0 && s[m[2]-1] == '/' && strings.HasSuffix(s[m[2]:m[3]], "secrets") &&
			strings.HasPrefix(s[m[4]:m[5]], ": ") && pathErrorWords[strings.TrimSuffix(s[m[6]:m[7]], ":")]
		if isPath {
			continue
		}
		b.WriteString(s[last:m[6]])
		b.WriteString(TextRedacted)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}
