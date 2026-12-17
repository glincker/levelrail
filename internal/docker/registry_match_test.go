package docker

import "testing"

func TestCredentialFitsImage(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		host, image string
		want        bool
	}{
		{"docker.io", "nginx:1", true},
		{"https://index.docker.io/v1/", "acme/web:1", true},
		{"registry-1.docker.io", "docker.io/acme/web:1", true},
		{"GHCR.io:443", "ghcr.io/acme/web:1", true},
		{"reg.example:5000", "reg.example:5000/web:1", true},
		{"", "evil.example/web:1", true},
		{"reg.example", "evil.example/web:1", false},
		{"reg.example", "reg.example:5000/web:1", false},
		{"ghcr.io", "acme/web:1", false},
	} {
		if got := CredentialFitsImage(tt.host, tt.image); got != tt.want {
			t.Errorf("CredentialFitsImage(%q, %q) = %v, want %v", tt.host, tt.image, got, tt.want)
		}
	}
}

func TestCredentialFitsImageRejectsUnusableHost(t *testing.T) {
	t.Parallel()
	if CredentialFitsImage("https:///", "evil.example/web:1") {
		t.Error("a host that normalizes to nothing matched a registry")
	}
}
