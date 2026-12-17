// Package registryhost compares registry addresses the one way every credential match uses.
package registryhost

import "strings"

// Normalize reduces a registry address to host[:port]. Case, path, the https default
// port and the Docker Hub aliases are dropped; an http address keeps its port (80
// when unwritten), so a login saved for plain http never matches an https call.
func Normalize(address string) string {
	h := strings.ToLower(strings.TrimSpace(address))
	scheme := ""
	if s, rest, ok := strings.Cut(h, "://"); ok {
		scheme, h = s, rest
	}
	h, _, _ = strings.Cut(h, "/")
	if h == "" {
		return ""
	}
	if scheme != "http" {
		h = strings.TrimSuffix(h, ":443")
	} else if strings.LastIndex(h, ":") <= strings.LastIndex(h, "]") {
		h += ":80"
	}
	switch strings.TrimSuffix(h, ":80") {
	case "docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "hub.docker.com":
		return "docker.io"
	}
	return h
}
