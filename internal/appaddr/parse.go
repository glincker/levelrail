// Package appaddr reads the addresses apps call in their variables and checks
// them against what the other apps actually answer to. It never changes anything.
package appaddr

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

// Ref is one host and port found in a value. Start and End cover only the
// host[:port] part, so user, password, path and query are never copied out.
type Ref struct {
	Scheme     string
	Host       string
	Port       int
	Explicit   bool
	Start, End int
}

var (
	// Only web style schemes: database URLs belong to the database checks.
	urlRe      = regexp.MustCompile(`(?i)\b(https?|wss?|grpc|h2c|tcp)://[^\s,;"'<>]+`)
	schemeRe   = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://`)
	hostPortRe = regexp.MustCompile(`^(\[[0-9a-fA-F:]+\]|[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9.])?)(?::(\d{1,5}))?$`)

	addressKeyRe = regexp.MustCompile(`(?i)(URL|URI|HOST|ADDR|ADDRESS|ENDPOINT|UPSTREAM|SERVER|API|SERVICE|BACKEND|ORIGIN)`)
	privateKeyRe = regexp.MustCompile(`(?i)(TOKEN|PASSWORD|PASSWD|SECRET|_KEY$|^KEY$)`)
	// These name where this app listens or which browsers may call it, not what it calls.
	inboundKeyRe = regexp.MustCompile(`(?i)(CORS|ALLOWED|ORIGINS?$|REDIRECT|CALLBACK|BIND|LISTEN|NO_PROXY)`)
)

var browserPrefixes = []string{"NEXT_PUBLIC_", "VITE_", "REACT_APP_", "PUBLIC_", "NUXT_PUBLIC_", "EXPO_PUBLIC_", "GATSBY_", "VUE_APP_"}

// BrowserKey reports a variable a build ships to the visitor's browser.
func BrowserKey(key string) bool {
	// ref: e23eeee6b2b5
	up := strings.ToUpper(key)
	for _, p := range browserPrefixes {
		if strings.HasPrefix(up, p) {
			return true
		}
	}
	return false
}

// AddressKey reports a variable name that usually holds an address.
func AddressKey(key string) bool {
	return addressKeyRe.MatchString(key) && !privateKeyRe.MatchString(key)
}

var schemePorts = map[string]int{"http": 80, "ws": 80, "h2c": 80, "https": 443, "wss": 443}

// Parse returns the full URLs and host:port pairs in one variable value.
func Parse(key, value string) []Ref {
	if strings.Contains(value, "://") {
		return parseURLs(value)
	}
	// With an "@" a "user:password" could read as host:port.
	if !AddressKey(key) || strings.Contains(value, "@") {
		return nil
	}
	var out []Ref
	offset := 0
	for _, item := range strings.Split(value, ",") {
		trimmed := strings.TrimSpace(item)
		start := offset + strings.Index(item, trimmed)
		offset += len(item) + 1
		r, ok := parseAuthority(trimmed)
		if !ok || !r.Explicit || (!IsLoopback(r.Host) && !strings.ContainsAny(r.Host, "abcdefghijklmnopqrstuvwxyz")) {
			continue
		}
		r.Start, r.End = start, start+len(trimmed)
		out = append(out, r)
	}
	return out
}

func parseURLs(value string) []Ref {
	var out []Ref
	for _, m := range urlRe.FindAllStringSubmatchIndex(value, -1) {
		// A match cut short before an "@" stopped inside the user or password.
		tail := value[m[1]:]
		if next := schemeRe.FindStringIndex(tail); next != nil {
			tail = tail[:next[0]]
		}
		if strings.ContainsRune(tail, '@') {
			continue
		}
		scheme := strings.ToLower(value[m[2]:m[3]])
		start := m[3] + len("://")
		rest := value[start:m[1]]
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		authority := rest[:end]
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			start, authority = start+at+1, authority[at+1:]
		} else if strings.ContainsRune(rest[end:], '@') {
			// An unescaped password can hold "/" or "#": reading a host here could expose part of it.
			continue
		}
		r, ok := parseAuthority(authority)
		if !ok {
			continue
		}
		r.Scheme, r.Start, r.End = scheme, start, start+len(authority)
		if !r.Explicit {
			r.Port = schemePorts[scheme]
		}
		if r.Port == 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

func parseAuthority(s string) (Ref, bool) {
	m := hostPortRe.FindStringSubmatch(s)
	if m == nil {
		return Ref{}, false
	}
	r := Ref{Host: strings.TrimSuffix(strings.ToLower(strings.Trim(m[1], "[]")), ".")}
	if m[2] != "" {
		p, err := strconv.Atoi(m[2])
		if err != nil || p < 1 || p > 65535 {
			return Ref{}, false
		}
		r.Port, r.Explicit = p, true
	}
	return r, true
}

// IsLoopback reports a host that means "this container".
func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
