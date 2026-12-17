package registryhost

import "testing"

func TestNormalize(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Reg.Lan:443": "reg.lan", "https://reg.lan/": "reg.lan", "http://reg.lan": "reg.lan:80",
		"http://localhost:5000": "localhost:5000", "reg.lan:5000": "reg.lan:5000", "http://reg.lan:443": "reg.lan:443",
		"hub.docker.com": "docker.io", "registry.hub.docker.com": "docker.io", "https://index.docker.io/v1/": "docker.io",
		"[::1]:5000": "[::1]:5000", "": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
