package main

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

const monitorTargetExamples = "https://example.com/health, example.com:443 or example.com"

// monitorTargetSpec is what one positional target says about the monitor.
type monitorTargetSpec struct {
	kind, name, url, host string
	port                  int
}

func (t monitorTargetSpec) String() string {
	// ref: 65778d3ee60e
	switch {
	case t.kind == "websocket":
		return "a websocket check of " + t.url
	case t.url != "":
		return "an http check of " + t.url
	case t.port != 0:
		return fmt.Sprintf("a %s check of %s", t.kind, net.JoinHostPort(t.host, strconv.Itoa(t.port)))
	}
	return fmt.Sprintf("a %s check of %s", t.kind, t.host)
}

func parseMonitorTarget(target string) (monitorTargetSpec, error) {
	authority := target
	if _, rest, ok := strings.Cut(target, "://"); ok {
		authority, _, _ = strings.Cut(rest, "/")
		authority, _, _ = strings.Cut(authority, "?")
		authority, _, _ = strings.Cut(authority, "#")
	}
	// The address is not repeated: it may hold a password.
	if strings.Contains(authority, "@") {
		return monitorTargetSpec{}, newValidationError("the target carries a user name or password, remove it: a monitor stores no login in its address")
	}
	bad := newValidationError("cannot read the target %q, try %s", target, monitorTargetExamples)
	if strings.Contains(target, "@") {
		bad = newValidationError("cannot read the target, try %s", monitorTargetExamples)
	}
	if scheme, rest, ok := strings.Cut(target, "://"); ok {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" {
			return monitorTargetSpec{}, bad
		}
		switch strings.ToLower(scheme) {
		case "http", "https":
			return monitorTargetSpec{kind: "http", name: u.Hostname(), url: target}, nil
		case "ws", "wss":
			return monitorTargetSpec{kind: "websocket", name: u.Hostname(), url: target}, nil
		case "tcp", "tls":
			return monitorHostPort(rest, strings.ToLower(scheme), bad)
		}
		return monitorTargetSpec{}, bad
	}
	if _, _, err := net.SplitHostPort(target); err == nil {
		return monitorHostPort(target, "", bad)
	}
	host := strings.TrimSuffix(strings.TrimPrefix(target, "["), "]")
	if host == "" || (net.ParseIP(host) == nil && strings.ContainsAny(host, ":/[] ?#")) {
		return monitorTargetSpec{}, bad
	}
	return monitorTargetSpec{kind: "ping", name: host, host: host}, nil
}

// monitorHostPort reads host:port; without a scheme, port 443 means a certificate check.
func monitorHostPort(target, kind string, bad error) (monitorTargetSpec, error) {
	host, p, err := net.SplitHostPort(target)
	port, perr := strconv.Atoi(p)
	if err != nil || perr != nil || host == "" || port < 1 || port > 65535 {
		return monitorTargetSpec{}, bad
	}
	if kind == "" {
		kind = "tcp"
		if port == 443 {
			kind = "tls"
		}
	}
	return monitorTargetSpec{kind: kind, name: host, host: host, port: port}, nil
}

// apply fills f from the target. Flags the user set win, unless they describe something else.
func (t monitorTargetSpec) apply(target string, f *monitorFlags, kind *string, set map[string]bool) (monitorTargetSpec, error) {
	clash := func(flag, value string) error {
		return newValidationError("--%s %s does not fit the target %q, drop one of them", flag, value, target)
	}
	if set["url"] && f.url != t.url {
		return t, clash("url", f.url)
	}
	if set["host"] && f.host != t.host {
		return t, clash("host", f.host)
	}
	if set["port"] {
		switch {
		case t.url != "" || (t.port != 0 && f.port != t.port):
			return t, clash("port", strconv.Itoa(f.port))
		case t.port == 0:
			t.port = f.port
			if !set["kind"] {
				t.kind = "tcp"
				if f.port == 443 {
					t.kind = "tls"
				}
			}
		}
	}
	if set["kind"] {
		fits := *kind == t.kind
		switch {
		case t.url != "":
		case strings.HasPrefix(target, "tcp://") || strings.HasPrefix(target, "tls://"):
		case t.port != 0:
			fits = *kind == "tcp" || *kind == "tls"
		default:
			fits = *kind == "ping" || *kind == "dns" || *kind == "tls"
		}
		if !fits {
			return t, clash("kind", *kind)
		}
		t.kind = *kind
	}
	if !set["name"] {
		f.name = t.name
	}
	*kind, f.url, f.host, f.port = t.kind, t.url, t.host, t.port
	return t, nil
}
