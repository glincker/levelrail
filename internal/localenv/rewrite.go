// Package localenv points server side database addresses in an app's variables at local ports.
package localenv

import (
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LoopbackHost is the only address a rewritten variable ever names.
const LoopbackHost = "127.0.0.1"

// Target maps the host name an app uses on the server to a local port.
type Target struct {
	Host string
	Port int
}

// Result names what Rewrite did. It holds variable names only, never values.
type Result struct {
	Changed []string
	// NoPort maps a host variable without a port variable next to it to the local port the app must use.
	NoPort map[string]int
}

var (
	goDSNRE    = regexp.MustCompile(`tcp\(([^():]+)(?::\d+)?\)`)
	keywordRE  = regexp.MustCompile(`(^|\s)host=([^\s'"]+)`)
	keyPortRE  = regexp.MustCompile(`(^|\s)port=\d+`)
	digitsRE   = regexp.MustCompile(`^\d+$`)
	hostSuffix = []string{"HOSTNAME", "HOST", "SERVER"}
)

type table map[string]int

func (t table) port(host string) (int, bool) {
	p, ok := t[strings.ToLower(host)]
	return p, ok
}

func newTable(targets []Target) table {
	t := table{}
	for _, x := range targets {
		t[strings.ToLower(x.Host)] = x.Port
	}
	return t
}

// Rewrite changes env in place: URLs, host:port lists, driver DSNs, and a bare host with its port variable.
func Rewrite(env map[string]string, targets []Target) Result {
	t := newTable(targets)
	res := Result{NoPort: map[string]int{}}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	changed := map[string]bool{}
	ports := map[string]int{}
	for _, k := range keys {
		v := env[k]
		if port, ok := t.port(strings.TrimSpace(v)); ok {
			env[k] = LoopbackHost
			changed[k] = true
			if sib, found := portSibling(env, k); found {
				ports[sib] = port
			} else {
				res.NoPort[k] = port
			}
			continue
		}
		if nv := rewriteValue(v, t); nv != v {
			env[k] = nv
			changed[k] = true
		}
	}
	for k, p := range ports {
		env[k] = strconv.Itoa(p)
		changed[k] = true
	}
	for k := range changed {
		res.Changed = append(res.Changed, k)
	}
	sort.Strings(res.Changed)
	return res
}

// Hosts returns which of the candidate hosts any value in env points at.
func Hosts(env map[string]string, candidates []string) []string {
	var out []string
	for _, h := range candidates {
		t := newTable([]Target{{Host: h, Port: 1}})
		for _, v := range env {
			if _, bare := t.port(strings.TrimSpace(v)); bare || rewriteValue(v, t) != v {
				out = append(out, h)
				break
			}
		}
	}
	return out
}

// portSibling finds the numeric port variable that belongs to a host variable, for example DB_HOST and DB_PORT.
func portSibling(env map[string]string, key string) (string, bool) {
	upper := strings.ToUpper(key)
	for _, s := range hostSuffix {
		if !strings.HasSuffix(upper, s) {
			continue
		}
		want := upper[:len(upper)-len(s)] + "PORT"
		for k, v := range env {
			if strings.ToUpper(k) == want && digitsRE.MatchString(strings.TrimSpace(v)) {
				return k, true
			}
		}
		return "", false
	}
	return "", false
}

func rewriteValue(v string, t table) string {
	switch {
	case strings.Contains(v, "://"):
		return rewriteURLs(v, t)
	case strings.Contains(v, "tcp("):
		return goDSNRE.ReplaceAllStringFunc(v, func(m string) string {
			if p, ok := t.port(goDSNRE.FindStringSubmatch(m)[1]); ok {
				return "tcp(" + local(p) + ")"
			}
			return m
		})
	case keywordRE.MatchString(v):
		return rewriteKeywords(v, t)
	}
	return rewriteHostList(v, t, false)
}

// rewriteURLs edits the text in place, so an escaped password is never re-encoded.
func rewriteURLs(v string, t table) string {
	var b strings.Builder
	for {
		i := strings.Index(v, "://")
		if i < 0 {
			b.WriteString(v)
			return b.String()
		}
		b.WriteString(v[:i+3])
		v = v[i+3:]
		end := strings.IndexAny(v, "/?# \t\r\n\"'")
		if end < 0 {
			end = len(v)
		}
		// In a comma separated list of URLs the next "://" starts here, so leave its colon for the next round.
		if end > 0 && v[end-1] == ':' && strings.HasPrefix(v[end:], "//") {
			end--
		}
		authority := v[:end]
		at := strings.LastIndexByte(authority, '@') + 1
		b.WriteString(authority[:at])
		b.WriteString(rewriteHostList(authority[at:], t, true))
		v = v[end:]
	}
}

// rewriteHostList handles host:port entries split by commas. addPort covers a URL that relies on the engine's default port.
func rewriteHostList(v string, t table, addPort bool) string {
	parts := strings.Split(v, ",")
	for i, part := range parts {
		host, port, hasPort := strings.Cut(strings.TrimSpace(part), ":")
		p, ok := t.port(host)
		if !ok || (hasPort && !digitsRE.MatchString(port)) || (!hasPort && !addPort) {
			continue
		}
		parts[i] = local(p)
	}
	return strings.Join(parts, ",")
}

func rewriteKeywords(v string, t table) string {
	p, ok := t.port(keywordRE.FindStringSubmatch(v)[2])
	if !ok {
		return v
	}
	out := keywordRE.ReplaceAllString(v, "${1}host="+LoopbackHost)
	if keyPortRE.MatchString(out) {
		return keyPortRE.ReplaceAllString(out, "${1}port="+strconv.Itoa(p))
	}
	return out + " port=" + strconv.Itoa(p)
}

func local(port int) string { return net.JoinHostPort(LoopbackHost, strconv.Itoa(port)) }

// Login is what a connection URL needs. Password is never logged by this package.
type Login struct {
	Engine, User, Password, Database string
	Port                             int
	TLS                              bool
}

// NeedsPassword reports whether the engine's connection URL carries a password that can be read back.
func NeedsPassword(engine string) bool {
	switch engine {
	case "postgres", "mysql", "mariadb", "mongodb", "documentdb", "clickhouse", "nats", "rabbitmq":
		return true
	}
	return false
}

// URL builds the URL the server would inject, on the local port. ok is false for an engine without a known form.
func URL(l Login) (string, bool) {
	addr := local(l.Port)
	u := url.URL{Host: addr, User: url.UserPassword(l.User, l.Password)}
	switch l.Engine {
	case "redis", "valkey", "keydb", "dragonfly":
		u.Scheme, u.User = pick(l.TLS, "rediss", "redis"), nil
		if l.Password != "" {
			u.User = url.UserPassword("", l.Password)
		}
		return u.String(), true
	case "memcached":
		return addr, true
	case "dynamodb":
		return "http://" + addr, true
	case "meilisearch", "qdrant", "typesense":
		return pick(l.TLS, "https://", "http://") + addr, true
	case "nats":
		u.Scheme = pick(l.TLS, "tls", "nats")
		return u.String(), true
	case "rabbitmq":
		u.Scheme = "amqp"
		return u.String(), true
	case "postgres":
		u.RawQuery = pick(l.TLS, "sslmode=require", "")
	case "clickhouse":
		u.RawQuery = pick(l.TLS, "secure=true", "")
	case "mongodb":
		u.RawQuery = "authSource=admin"
	case "documentdb":
		u.RawQuery = "tls=true&tlsAllowInvalidCertificates=true&authSource=admin&directConnection=true"
	case "mysql", "mariadb":
	default:
		return "", false
	}
	u.Scheme = pick(l.Engine == "documentdb", "mongodb", l.Engine)
	u.Path = "/" + l.Database
	return u.String(), true
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}
