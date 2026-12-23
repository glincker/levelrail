package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/envsensitive"
)

var (
	jsonSecretRe    = regexp.MustCompile(`("([^"\\]+)"\s*:\s*")((?:[^"\\]|\\.)*)(")`)
	jsonEscSecretRe = regexp.MustCompile(`(\\"([^"\\]+)\\"\s*:\s*\\")((?:[^"\\]|\\[^"])*)(\\")`)
	stdinPipeRe     = regexp.MustCompile(`\b(?:echo|printf)\s+((?:-n\s+)?(?:'%s'\s+|"%s"\s+|%s\s+)?)('[^']*'|"[^"]*"|[^\s|;&]+)(\s*\|\s*(?:docker|podman)\s+login\b[^|;&]*--password-stdin)`)
	envAssignRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	shortFlagByCmd  = map[string]byte{"mysql": 'p', "mysqldump": 'p', "mysqladmin": 'p', "mariadb": 'p', "mariadb-dump": 'p', "sshpass": 'p', "redis-cli": 'a'}
	portLikeRe      = regexp.MustCompile(`^([0-9.]+:)?[0-9]+(:[0-9]+)?(/(tcp|udp))?$`)
	placeholderRe   = regexp.MustCompile(`\$\{SERVICE_SECRET_[A-Z0-9_]+\}`)
	pureVarRe       = regexp.MustCompile(`^\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)$`)
	leftoverRunRe   = regexp.MustCompile(`[A-Za-z0-9_+/=.\-]{16,}`)
	leftoverURLRe   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.\-]*://[^\s'"]+`)
)

// wrapperWords run or introduce another command, so the next word is still
// a command word.
var wrapperWords = map[string]bool{"exec": true, "env": true, "sudo": true, "nohup": true, "then": true, "do": true, "else": true, "time": true, "command": true, "if": true, "elif": true, "while": true, "until": true, "!": true, "{": true, "nice": true}

const (
	pendNone = iota
	pendValue
	pendHeader
)

// argvRedactor holds the scan state across entries, so a flag in one argv
// entry marks the value in the next.
type argvRedactor struct {
	next    func() string
	pending int
	shortP  bool
	// atStart is true where the next word is a command word; cmd is the
	// current simple command's basename, which gates the short password flags.
	atStart bool
	cmd     string
	// script is true for the entry after sh -c, where the shell expands $VAR
	// and $(...); in exec form a leading $ is a literal character.
	script bool
	// afterC marks the token right after a -c flag, whose quoted text is a script.
	afterC bool
	// userVal marks the value after -u, --user or --proxy-user.
	userVal bool
}

// templateSafeArgv replaces secret looking values inside command or
// entrypoint entries with install time prompted placeholders. The key holds
// the service and list names so it is unique per service.
func templateSafeArgv(service, kind string, in []string) []string {
	// ref: b75e49d1a68d
	if len(in) == 0 {
		return in
	}
	prefix := placeholderKeyPart(service) + "_" + kind + "_SECRET_"
	// Start above any placeholder already present so a new literal never reuses its key.
	n := highestPlaceholder(in, prefix)
	mint := func() string {
		n++
		return compose.SecretPlaceholder(fmt.Sprintf("%s%d", prefix, n))
	}
	out := redactList(in, func(int) string { return mint() })
	// Backstop: a second pass over the result. Anything the heuristics still
	// find (or a secret shaped leftover) replaces the whole entry.
	dirty := make([]bool, len(out))
	redactList(out, func(i int) string {
		dirty[i] = true
		return "X"
	})
	for i := range out {
		if dirty[i] || leftoverSecret(out[i]) {
			out[i] = mint()
		}
	}
	return out
}

func highestPlaceholder(in []string, prefix string) int {
	top := 0
	for _, e := range in {
		for _, m := range placeholderRe.FindAllString(e, -1) {
			key := strings.TrimSuffix(strings.TrimPrefix(m, "${SERVICE_SECRET_"), "}")
			if num, ok := strings.CutPrefix(key, prefix); ok {
				if v, err := strconv.Atoi(num); err == nil && v > top {
					top = v
				}
			}
		}
	}
	return top
}

func redactList(in []string, next func(i int) string) []string {
	cur := 0
	r := &argvRedactor{atStart: true, next: func() string { return next(cur) }}
	out := make([]string, len(in))
	for i, arg := range in {
		cur = i
		r.script = i > 0 && isShellCFlag(in[i-1])
		switch {
		case r.userVal:
			r.userVal = false
			out[i] = r.userPass(arg)
		case r.pending == pendValue:
			out[i] = arg
			if !isSafeValue(arg, r.script) {
				out[i] = r.next()
			}
			r.pending = pendNone
		case r.shortP:
			r.shortP = false
			if strings.HasPrefix(arg, "-") || portLikeRe.MatchString(arg) || isSafeValue(arg, r.script) {
				out[i] = r.scan(arg)
			} else {
				out[i] = r.next()
			}
		default:
			if r.script {
				r.atStart, r.cmd = true, ""
			}
			out[i] = r.scan(arg)
			if r.script {
				r.atStart = false
			}
		}
	}
	return out
}

var digestRe = regexp.MustCompile(`^(?:[^@\s]*@)?(?:sha256:)?(?:[0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

// publicDigest is a commit id or image digest, which is public by design.
func publicDigest(v string) bool { return digestRe.MatchString(v) }

var userFlags = map[string]bool{"-u": true, "--user": true, "--proxy-user": true}

// keepUserFlag lists programs whose -u takes user:group, not user:password.
var keepUserFlag = map[string]bool{"docker": true, "podman": true, "nerdctl": true, "chown": true, "chgrp": true, "install": true, "kubectl": true}

// userPass redacts the password of a user:pass value.
func (r *argvRedactor) userPass(v string) string {
	u := unquote(v)
	i := strings.Index(u, ":")
	if i < 0 || i == len(u)-1 || keepUserFlag[r.cmd] || isSafeValue(u[i+1:], r.script) {
		return v
	}
	if allDigits(u[:i]) && allDigits(u[i+1:]) {
		return v
	}
	return u[:i+1] + r.next()
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// isShellCFlag matches -c, -lc, -ec and the like.
func isShellCFlag(a string) bool {
	return len(a) >= 2 && a[0] == '-' && a[1] != '-' && strings.HasSuffix(a, "c")
}

// leftoverSecret finds secret shaped text a pass left in an entry.
func leftoverSecret(entry string) bool {
	e := placeholderRe.ReplaceAllString(entry, " ")
	for _, m := range leftoverRunRe.FindAllString(e, -1) {
		if !publicDigest(m) && envredact.SensitiveValue("", m) {
			return true
		}
	}
	for _, m := range leftoverURLRe.FindAllString(e, -1) {
		if argvURLSecret(m) {
			return true
		}
	}
	return false
}

func isSafeValue(v string, script bool) bool {
	return placeholderRe.MatchString(v) && placeholderRe.FindString(v) == v || (script && pureExpansion(v))
}

// pureExpansion is a value that is only a variable or a command substitution
// (whose body was already scanned), so it holds no literal secret.
func pureExpansion(v string) bool {
	v = unquote(v)
	if pureVarRe.MatchString(v) {
		return true
	}
	if strings.HasPrefix(v, "$(") && strings.HasSuffix(v, ")") {
		return matchParen(v, 2) == len(v)-1
	}
	return len(v) >= 2 && v[0] == '`' && v[len(v)-1] == '`' && strings.Count(v, "`") == 2
}

// matchParen returns the index of the ) closing a $( whose body starts at
// from, or len(s) when unbalanced.
func matchParen(s string, from int) int {
	depth := 1
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(s)
}

// placeholderKeyPart maps a service name to an env key part. Names that
// need rewriting get a short hash so my-db and my_db never share a key.
func placeholderKeyPart(service string) string {
	key := strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) && c < 128 || unicode.IsDigit(c) {
			return unicode.ToUpper(c)
		}
		return '_'
	}, service)
	if strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			return -1
		}
		return c
	}, service) == "" {
		return key
	}
	sum := sha256.Sum256([]byte(service))
	return key + "_" + strings.ToUpper(hex.EncodeToString(sum[:2]))
}

// scan redacts one entry, which may be a whole sh -c script.
func (r *argvRedactor) scan(s string) string {
	if r.script {
		s = r.scanSubstitutions(s)
	}
	for _, re := range []*regexp.Regexp{jsonEscSecretRe, jsonSecretRe} {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if sub[3] != "" && !isSafeValue(sub[3], r.script) && (envredact.SensitiveName(sub[2]) || (!publicDigest(sub[3]) && envredact.SensitiveValue(sub[2], sub[3]))) {
				return sub[1] + r.next() + sub[4]
			}
			return m
		})
	}
	s = stdinPipeRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := stdinPipeRe.FindStringSubmatch(m)
		if isSafeValue(unquote(sub[2]), r.script) {
			return m
		}
		return m[:strings.Index(m, sub[2])] + r.next() + sub[3]
	})
	var b strings.Builder
	last := 0
	for _, loc := range shellTokens(s, r.script) {
		b.WriteString(s[last:loc[0]])
		b.WriteString(r.token(s[loc[0]:loc[1]]))
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func (r *argvRedactor) token(tok string) string {
	inner := unquote(tok)
	afterC := r.afterC
	r.afterC = isShellCFlag(tok)
	if r.script && strings.Trim(tok, ";&|()") == "" {
		r.atStart, r.cmd, r.pending, r.shortP = true, "", pendNone, false
		return tok
	}
	if r.atStart && !envAssignRe.MatchString(tok) {
		base := path.Base(inner)
		if wrapperWords[base] || (strings.HasPrefix(tok, "-") && r.cmd != "") {
			r.cmd = base
			return tok
		}
		r.cmd, r.atStart = base, false
		return tok
	}
	expansion := r.script && pureExpansion(inner)
	if r.userVal {
		r.userVal = false
		return r.userPass(tok)
	}
	switch {
	case r.pending == pendValue || (r.pending == pendHeader && !isAuthScheme(inner)):
		r.pending = pendNone
		if expansion || isSafeValue(inner, r.script) {
			return tok
		}
		return r.next()
	case r.pending == pendHeader:
		return tok
	case r.shortP:
		r.shortP = false
		if !strings.HasPrefix(inner, "-") && !portLikeRe.MatchString(inner) && !expansion && !isSafeValue(inner, r.script) {
			return r.next()
		}
	}
	if i := eqIndex(tok); i > 0 {
		key, val := strings.Trim(tok[:i], "-"), tok[i+1:]
		if key == "user" || key == "proxy-user" {
			return tok[:i+1] + r.userPass(val)
		}
		if uv := unquote(val); uv != "" && !isSafeValue(uv, r.script) && (envredact.SensitiveName(key) || (!publicDigest(uv) && (envredact.SensitiveValue(key, uv) || argvURLSecret(uv)))) {
			return tok[:i+1] + r.next()
		}
		return tok
	}
	switch {
	case strings.HasPrefix(tok, "-") && len(tok) > 1:
		name := strings.TrimLeft(tok, "-")
		letter, gated := shortFlagByCmd[r.cmd]
		switch {
		case userFlags[tok]:
			r.userVal = true
		case strings.HasPrefix(tok, "-u") && !strings.HasPrefix(tok, "--") && strings.Contains(tok, ":"):
			return "-u" + r.userPass(tok[2:])
		case gated && tok == "-"+string(letter):
			r.shortP = true
		case gated && letter == 'p' && tok[1] == 'p' && len(tok) > 2 && !portLikeRe.MatchString(tok[2:]) && !isSafeValue(tok[2:], r.script):
			return "-p" + r.next()
		case envredact.SensitiveName(name):
			r.pending = pendValue
		}
		return tok
	case strings.HasSuffix(inner, ":") && sensitiveHeader(strings.TrimSuffix(inner, ":")):
		r.pending = pendHeader
		return tok
	case isStrongScheme(inner):
		r.pending = pendValue
		return tok
	case expansion:
		return tok
	case tok != inner && strings.ContainsAny(inner, " \t"):
		// A quoted phrase such as a whole header: scan it with fresh state.
		sub := &argvRedactor{next: r.next, atStart: afterC, script: r.script}
		return tok[:1] + sub.scan(inner) + tok[len(tok)-1:]
	case inner != "" && !publicDigest(inner) && (envredact.SensitiveValue("", inner) || argvURLSecret(inner)):
		return r.next()
	}
	return tok
}

// scanSubstitutions redacts inside every $(...) and backtick body with a
// fresh scanner, since each starts its own command.
func (r *argvRedactor) scanSubstitutions(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case s[i] == '$' && i+1 < len(s) && s[i+1] == '(':
			j := matchParen(s, i+2)
			sub := &argvRedactor{next: r.next, atStart: true, script: true}
			b.WriteString("$(" + sub.scan(s[i+2:j]))
			if j < len(s) {
				b.WriteByte(')')
			}
			i = j + 1
		case s[i] == '`':
			j := strings.IndexByte(s[i+1:], '`')
			if j < 0 {
				b.WriteString(s[i:])
				return b.String()
			}
			sub := &argvRedactor{next: r.next, atStart: true, script: true}
			b.WriteString("`" + sub.scan(s[i+1:i+1+j]) + "`")
			i += j + 2
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

// argvURLSecret flags userinfo, secret webhooks and secret looking query
// values, but not a query key alone, so ?sort_key=name stays readable.
func argvURLSecret(v string) bool {
	if !strings.Contains(v, "://") {
		return false
	}
	base, query, _ := strings.Cut(v, "?")
	if envsensitive.URLCredentials(base) {
		return true
	}
	query, _, _ = strings.Cut(query, "#")
	vals, err := url.ParseQuery(query)
	if err != nil {
		return false
	}
	for k, vs := range vals {
		for _, qv := range vs {
			if qv != "" && (envredact.SensitiveValue("", qv) || strongSecretKey(k)) {
				return true
			}
		}
	}
	return false
}

// strongSecretKey is a secret name that is not just "...key" (sort_key,
// primary_key), which names an ordinary field.
func strongSecretKey(k string) bool {
	if !envredact.SensitiveName(k) {
		return false
	}
	l := strings.ToLower(k)
	if !strings.HasSuffix(l, "key") {
		return true
	}
	for _, w := range []string{"api", "access", "auth", "secret", "private", "signing", "encrypt", "license", "token", "pass"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

func sensitiveHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	return envredact.SensitiveName(name)
}

func isStrongScheme(s string) bool {
	l := strings.ToLower(s)
	return l == "bearer" || l == "basic"
}

func isAuthScheme(s string) bool {
	switch strings.ToLower(s) {
	case "bearer", "basic", "token", "digest", "negotiate":
		return true
	}
	return false
}

func unquote(tok string) string {
	if len(tok) >= 2 && (tok[0] == '"' || tok[0] == '\'') && tok[len(tok)-1] == tok[0] {
		return tok[1 : len(tok)-1]
	}
	return tok
}

// eqIndex finds the = of a key=value token, or -1 when a quote, slash or
// space comes first (a quoted phrase or a URL, not an assignment).
func eqIndex(tok string) int {
	for i := 0; i < len(tok); i++ {
		switch tok[i] {
		case '=':
			return i
		case '"', '\'', '/', ' ', '\t', ':':
			return -1
		}
	}
	return -1
}

// shellTokens splits on whitespace outside quotes and $(...). With ops, each
// run of ; & | is its own token so command boundaries are visible.
func shellTokens(s string, ops bool) [][2]int {
	var out [][2]int
	start, depth := -1, 0
	var quote byte
	flush := func(end int) {
		if start >= 0 {
			out = append(out, [2]int{start, end})
			start = -1
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
			} else if c == quote {
				quote = 0
			}
		case depth > 0:
			switch c {
			case '(':
				depth++
			case ')':
				depth--
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			depth++
			i++
			if start < 0 {
				start = i - 1
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
			if start < 0 {
				start = i
			}
		case ops && (c == '(' || c == ')'):
			flush(i)
			out = append(out, [2]int{i, i + 1})
		case ops && (c == ';' || c == '&' || c == '|'):
			flush(i)
			j := i
			for j < len(s) && (s[j] == ';' || s[j] == '&' || s[j] == '|') {
				j++
			}
			out = append(out, [2]int{i, j})
			i = j - 1
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flush(i)
		default:
			if start < 0 {
				start = i
			}
		}
	}
	flush(len(s))
	return out
}
