package registryhost

import "testing"

func TestImageSideFoldsOnlyRealHubHosts(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"docker.io": "docker.io", "index.docker.io": "docker.io", "registry-1.docker.io:443": "docker.io",
		"docker.io:80": "docker.io:80", "hub.docker.com": "hub.docker.com",
		"registry.hub.docker.com": "registry.hub.docker.com", "reg.lan:5000": "reg.lan:5000",
	} {
		if got := NormalizeImage(in); got != want {
			t.Errorf("NormalizeImage(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"docker.io:80": "docker.io:80", "http://docker.io:80": "docker.io"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
