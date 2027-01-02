package spec

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	proxyRuleKey   = regexp.MustCompile(`^traefik\.http\.routers\.[^.]+\.rule$`)
	proxyPortKey   = regexp.MustCompile(`^traefik\.http\.services\.[^.]+\.loadbalancer\.server\.port$`)
	proxyHost      = regexp.MustCompile("Host\\(`([^`]+)`\\)")
	proxyPlainRule = regexp.MustCompile("^\\s*Host\\(`[^`]+`\\)(\\s*\\|\\|\\s*Host\\(`[^`]+`\\))*\\s*$")
	proxyAccessKey = regexp.MustCompile(`^traefik\.http\.middlewares\.[^.]+\.(basicauth|digestauth|forwardauth|ipallowlist|ipwhitelist|ratelimit)(\.|$)`)
)

// ProxyLabels is what reverse proxy labels say about one container's routing.
type ProxyLabels struct {
	// Hosts holds every Host() name in any rule; PlainHosts only those of rules made of Host() alone.
	Hosts      []string
	PlainHosts []string
	// Port is the labelled backend port, 0 when none is set.
	Port int
	// UncarriedRules lists rule label keys with path, header, regex or combined matching.
	UncarriedRules []string
	// AccessControls lists middleware types that restricted who could reach the app.
	AccessControls []string
}

// ParseProxyLabels reads labels in key order. Nothing it returns claims a domain by itself.
func ParseProxyLabels(labels map[string]string) ProxyLabels {
	// ref: 1890bb971a21
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out ProxyLabels
	for _, k := range keys {
		v := labels[k]
		// Traefik matches label keys case insensitively, so ipAllowList counts too.
		if m := proxyAccessKey.FindStringSubmatch(strings.ToLower(k)); m != nil && !slices.Contains(out.AccessControls, m[1]) {
			out.AccessControls = append(out.AccessControls, m[1])
		}
		switch {
		case proxyRuleKey.MatchString(k):
			plain := proxyPlainRule.MatchString(v)
			if !plain {
				out.UncarriedRules = append(out.UncarriedRules, k)
			}
			for _, m := range proxyHost.FindAllStringSubmatch(v, -1) {
				h := strings.ToLower(m[1])
				if !slices.Contains(out.Hosts, h) {
					out.Hosts = append(out.Hosts, h)
				}
				if plain && !slices.Contains(out.PlainHosts, h) {
					out.PlainHosts = append(out.PlainHosts, h)
				}
			}
		case proxyPortKey.MatchString(k) && out.Port == 0:
			out.Port = firstLabelPort(v)
		}
	}
	return out
}

func firstLabelPort(list string) int {
	for p := range strings.SplitSeq(list, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 && n < 65536 {
			return n
		}
	}
	return 0
}
