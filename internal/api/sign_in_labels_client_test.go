package api

import "testing"

func TestSignInClientName(t *testing.T) {
	tests := []struct{ ua, want string }{
		{"levelrail-desktop/1.0 (Macintosh)", "desktop"},
		{"levelrail-cli/v1.2.3 (darwin/arm64)", "cli"},
		{"levelrail-mcp/v1.2.3", "mcp"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/120.0 Safari/537.36", "chrome"},
		{"Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15", ""},
		{"Totally Trusted Admin Console", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := signInClientName(browserLabel(tt.ua)); got != tt.want {
			t.Errorf("signInClientName(%q) = %q, want %q", tt.ua, got, tt.want)
		}
	}
}
