package envrules

import (
	"net"
	"regexp"
	"slices"
	"strings"
)

// Codes for values that save fine and then fail at run time.
const (
	CodeLoopback    Code = "loopback_host"
	CodePlaceholder Code = "placeholder"
	CodeQuoted      Code = "quoted"
	CodeURLEncoding Code = "url_unencoded"
)

var (
	urlScheme      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	dsnLoopback    = regexp.MustCompile(`(?i)(^|[ ;])(host|server)=(localhost|127\.\d+\.\d+\.\d+)($|[ ;:,])`)
	afterUserinfo  = regexp.MustCompile(`^[A-Za-z0-9._,:\[\]-]+($|[/?#])`)
	portThenDelim  = regexp.MustCompile(`^\d+[/?#]`)
	brokenPercent  = regexp.MustCompile(`%($|[^0-9A-Fa-f]|[0-9A-Fa-f]($|[^0-9A-Fa-f]))`)
	placeholderVal = regexp.MustCompile(`(?i)^(change[_-]?me|replace[_-]?me|todo|fixme|(your|my)[_-](api[_-]?key|secret([_-]?key)?|token|password)([_-]here)?|<[A-Za-z0-9 _-]*(key|secret|token|password)[A-Za-z0-9 _-]*>)$`)
)

var connectionSuffixes = []string{"_HOST", "_HOSTNAME", "_ADDR", "_ADDRESS", "_URL", "_URI", "_DSN", "_ENDPOINT", "_SERVER"}

// IsHint reports a code raised by Hints.
func IsHint(c Code) bool {
	// ref: 772b3fb22d00
	return c == CodeLoopback || c == CodePlaceholder || c == CodeQuoted || c == CodeURLEncoding
}

// HintWarnings keeps only the warnings raised by Hints.
func HintWarnings(in []Issue) []Issue {
	return slices.DeleteFunc(slices.Clone(in), func(i Issue) bool { return !IsHint(i.Code) })
}

// Hints flags a value that will likely fail at run time. dbHosts are the hosts
// of the app's linked databases. Messages never contain any part of the value.
func Hints(k, v string, dbHosts []string) []Issue {
	var out []Issue
	add := func(c Code, m string) { out = append(out, Issue{Key: k, Code: c, Message: k + ": " + m}) }
	if loopbackTarget(k, v) {
		m := "points at localhost, which inside a container is the app itself"
		if len(dbHosts) > 0 {
			m += "; for a linked database use the host " + strings.Join(dbHosts, " or ")
		} else {
			m += "; use the service's host name"
		}
		add(CodeLoopback, m)
	}
	if placeholderVal.MatchString(v) {
		add(CodePlaceholder, "the value looks like a placeholder and is stored as is")
	}
	if wrappedInQuotes(v) {
		add(CodeQuoted, "the value is wrapped in quotes, which are stored as part of it")
	}
	if unencodedURLPassword(v) {
		add(CodeURLEncoding, "the password in this URL needs percent-encoding: @ as %40, # as %23, / as %2F, ? as %3F, % as %25")
	}
	return out
}

func wrappedInQuotes(v string) bool {
	if len(v) < 2 || (v[0] != '"' && v[0] != '\'') || v[len(v)-1] != v[0] {
		return false
	}
	return !strings.ContainsRune(v[1:len(v)-1], rune(v[0]))
}

func isLoopback(host string) bool {
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loopbackTarget reports a value used to connect somewhere on loopback; bind and listen settings are left alone.
func loopbackTarget(k, v string) bool {
	upper := strings.ToUpper(k)
	if strings.Contains(upper, "BIND") || strings.Contains(upper, "LISTEN") {
		return false
	}
	if dsnLoopback.MatchString(v) {
		return true
	}
	if loc := urlScheme.FindString(v); loc != "" {
		rest := v[len(loc):]
		if i := strings.LastIndex(rest, "@"); i >= 0 && afterUserinfo.MatchString(rest[i+1:]) {
			rest = rest[i+1:]
		}
		if i := strings.IndexAny(rest, "/?#,"); i >= 0 {
			rest = rest[:i]
		}
		return isLoopback(hostOnly(rest))
	}
	if !slices.ContainsFunc(connectionSuffixes, func(s string) bool { return strings.HasSuffix(upper, s) }) {
		return false
	}
	return isLoopback(hostOnly(v))
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// unencodedURLPassword reports a URL whose password holds a character that changes how the URL is split.
func unencodedURLPassword(v string) bool {
	loc := urlScheme.FindString(v)
	if loc == "" || strings.ContainsAny(v, "\r\n") {
		return false
	}
	rest := v[len(loc):]
	at := strings.LastIndex(rest, "@")
	if at < 0 || !afterUserinfo.MatchString(rest[at+1:]) {
		return false
	}
	user, pass, ok := strings.Cut(rest[:at], ":")
	// host:port/path?x=a@b is not userinfo.
	if !ok || strings.ContainsAny(user, "/?#") || portThenDelim.MatchString(pass) {
		return false
	}
	return strings.ContainsAny(pass, "@#/? ") || brokenPercent.MatchString(pass)
}
