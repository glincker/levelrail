package secretmask

import "testing"

func TestRedactTextSecretsPath(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"path error stays readable", "open /var/lib/levelrail-secrets: permission denied", "open /var/lib/levelrail-secrets: permission denied"},
		{"assignment still masked", "client_secret: abc123", "client_secret: [redacted]"},
		{"path with a value that is not a word", "/run/secrets: abc123", "/run/secrets: [redacted]"},
		{"path with a plain word value", "/run/secrets: hunter", "/run/secrets: [redacted]"},
		{"missing path stays readable", "stat /run/secrets: no such file or directory", "stat /run/secrets: no such file or directory"},
		{"path with equals", "/run/secrets=hunter", "/run/secrets=[redacted]"},
		{"singular name after a slash", "/run/client_secret: hunter", "/run/client_secret: [redacted]"},
		{"no leading path", "secrets: hunter", "secrets: [redacted]"},
		{"later assignment on the same line", "/x/secrets: denied token=abc123", "/x/secrets: denied token=[redacted]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RedactText(c.in); got != c.want {
				t.Errorf("RedactText(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
