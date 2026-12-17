package docker

import "strings"

// NormalizeRegistryHost makes two spellings of one registry compare equal:
// scheme, path, case, the default port and the Docker Hub aliases are dropped.
func NormalizeRegistryHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	port := ":443"
	if scheme, rest, ok := strings.Cut(h, "://"); ok {
		if scheme == "http" {
			port = ":80"
		}
		h = rest
	}
	h, _, _ = strings.Cut(h, "/")
	h = strings.TrimSuffix(h, port)
	switch h {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		return "docker.io"
	}
	return h
}

// CredentialFitsImage reports whether a login stored for registryHost may be sent when
// pulling or querying image. A credential saved without a host is not restricted.
func CredentialFitsImage(registryHost, image string) bool {
	want := NormalizeRegistryHost(registryHost)
	return want == "" || want == NormalizeRegistryHost(RegistryHost(image))
}
