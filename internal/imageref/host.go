// Package imageref reads image references and registry addresses. It has no
// container access, so the CLI may import it.
package imageref

import (
	"strings"

	"github.com/distribution/reference"
)

// RegistryHost returns the registry domain a reference pulls from.
func RegistryHost(ref string) string {
	// ref: 22d1cca4159f
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	return reference.Domain(named)
}

// Normalize reduces a saved registry address to host[:port]. Case, path, the https
// default port and the Docker Hub aliases are dropped; an http address keeps its port
// (80 when unwritten), so a login saved for plain http never matches an https call.
func Normalize(address string) string {
	// ref: 841846f3910c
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
	name := h
	if scheme == "http" {
		name = strings.TrimSuffix(h, ":80")
	}
	switch name {
	// The two web names are what people type when saving a Hub login; no image pulls from them.
	case "registry.hub.docker.com", "hub.docker.com":
		return "docker.io"
	}
	if isHubRegistry(name) {
		return "docker.io"
	}
	return h
}

// NormalizeImage is Normalize for the host an image reference names. Only the hosts
// Docker itself treats as Hub are folded, so no other host receives a Hub login.
func NormalizeImage(host string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ":443")
	if isHubRegistry(h) {
		return "docker.io"
	}
	return h
}

func isHubRegistry(h string) bool {
	return h == "docker.io" || h == "index.docker.io" || h == "registry-1.docker.io"
}
