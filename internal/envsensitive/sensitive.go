// Package envsensitive holds the name and value heuristics that mark an
// environment entry as secret. It imports only the standard library so
// low-level packages can use it without inheriting envredact dependents.
package envsensitive

import (
	"net/url"
	"strings"
	"unicode"
)

const minTokenLen = 32

var sensitiveSegments = map[string]bool{
	"KEY": true, "SECRET": true, "TOKEN": true, "PASSWORD": true, "PASSWD": true,
	"PWD": true, "PASS": true, "PRIVATE": true, "CREDENTIAL": true, "CREDENTIALS": true,
	"DSN": true, "AUTH": true, "SIGNING": true, "ENCRYPTION": true, "SALT": true,
	"PEPPER": true, "APIKEY": true, "SECRETKEY": true, "ACCESSKEY": true, "CONNSTR": true,
}

var sensitiveSubstrings = []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN", "CREDENTIAL", "PRIVATE", "DATABASE_URL", "APIKEY", "API_KEY"}

// valueHeuristicSkip marks names whose long hex values are identifiers,
// not credentials (commit SHAs, image digests, build versions).
var valueHeuristicSkip = map[string]bool{"SHA": true, "COMMIT": true, "REVISION": true, "VERSION": true, "DIGEST": true, "BUILD": true, "RELEASE": true}

var knownTokenPrefixes = []string{"sk_live_", "sk_test_", "rk_live_", "ghp_", "gho_", "ghs_", "ghu_", "github_pat_", "glpat-", "xoxb-", "xoxp-", "xoxa-", "xapp-", "AKIA", "ASIA", "AIza", "SG.", "npm_", "hf_", "sk-"}

func segments(key string) []string {
	return strings.FieldsFunc(strings.ToUpper(key), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Name reports whether key's name alone marks it sensitive.
func Name(key string) bool {
	up := strings.ToUpper(key)
	for _, s := range sensitiveSubstrings {
		if strings.Contains(up, s) {
			return true
		}
	}
	for _, seg := range segments(key) {
		if sensitiveSegments[seg] {
			return true
		}
	}
	return false
}

// Value reports whether value looks like key material on its own.
func Value(key, value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return false
	}
	if strings.Contains(v, "-----BEGIN ") {
		return true
	}
	if urlCredentials(v, false) {
		return true
	}
	if looksLikeJWT(v) {
		return true
	}
	for _, p := range knownTokenPrefixes {
		if strings.HasPrefix(v, p) && len(v) >= len(p)+16 && !strings.ContainsAny(v, " \t") {
			return true
		}
	}
	for _, seg := range segments(key) {
		if valueHeuristicSkip[seg] {
			return false
		}
	}
	return looksLikeHex(v) || looksLikeBase64(v)
}

// URLCredentials is the strict URL check for places that must never keep a
// credential: any userinfo at all counts, not only token shaped usernames.
func URLCredentials(v string) bool { return urlCredentials(strings.TrimSpace(v), true) }

// urlCredentials flags URLs that carry credentials: a password, a token
// shaped (or, when strict, any) username, and only when strict an
// unparsable authority with an at sign or a secret query key, or a webhook endpoint whose path is secret.
func urlCredentials(v string, strict bool) bool {
	if !strings.Contains(v, "://") {
		return false
	}
	u, err := url.Parse(v)
	if err != nil {
		// Only the strict path guesses: scp style git URLs also fail to parse.
		return strict && strings.Contains(v, "@")
	}
	if u.User != nil {
		p, _ := u.User.Password()
		name := u.User.Username()
		if p != "" || (name != "" && (strict || tokenShaped(name))) {
			return true
		}
	}
	for k, vals := range u.Query() {
		if !strict || !Name(k) {
			continue
		}
		for _, qv := range vals {
			if qv != "" {
				return true
			}
		}
	}
	return secretWebhook(u)
}

func tokenShaped(v string) bool {
	if looksLikeJWT(v) || looksLikeHex(v) || looksLikeBase64(v) {
		return true
	}
	for _, p := range knownTokenPrefixes {
		if strings.HasPrefix(v, p) && len(v) >= len(p)+16 {
			return true
		}
	}
	return false
}

func secretWebhook(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.Path)
	switch {
	case host == "hooks.slack.com":
		return strings.HasPrefix(path, "/services/") || strings.HasPrefix(path, "/triggers/")
	case host == "discord.com" || host == "discordapp.com" || strings.HasSuffix(host, ".discord.com"):
		return strings.HasPrefix(path, "/api/webhooks/") || strings.Contains(path, "/api/v") && strings.Contains(path, "/webhooks/")
	case host == "outlook.office.com" || host == "outlook.office365.com" || strings.HasSuffix(host, ".webhook.office.com"):
		return strings.Contains(path, "/webhook")
	case host == "api.telegram.org":
		return strings.HasPrefix(path, "/bot")
	}
	return false
}

func looksLikeJWT(v string) bool {
	if !strings.HasPrefix(v, "eyJ") {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts[:2] {
		if len(p) < 4 || !allIn(p, isBase64URLRune) {
			return false
		}
	}
	return true
}

func looksLikeHex(v string) bool {
	if len(v) < minTokenLen || !allIn(v, isHexRune) {
		return false
	}
	return strings.ContainsAny(v, "0123456789") && strings.ContainsAny(strings.ToLower(v), "abcdef")
}

func looksLikeBase64(v string) bool {
	if len(v) < minTokenLen || !allIn(v, isBase64AnyRune) {
		return false
	}
	var upper, lower, digit bool
	for _, r := range v {
		switch {
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= '0' && r <= '9':
			digit = true
		}
	}
	return upper && lower && digit
}

func allIn(s string, ok func(rune) bool) bool {
	for _, r := range s {
		if !ok(r) {
			return false
		}
	}
	return true
}

func isHexRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

func isBase64URLRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' || r == '_' || r == '='
}

func isBase64AnyRune(r rune) bool {
	return isBase64URLRune(r) || r == '+' || r == '/'
}
