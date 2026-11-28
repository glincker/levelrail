package envsensitive_test

import (
	"testing"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/envsensitive"
)

// dockerguard drops labels through envsensitive; envredact must agree.
func TestMatchesEnvredact(t *testing.T) {
	cases := []struct{ k, v string }{
		{"DB_PASSWORD", "x"},
		{"com.example.api_key", "abc"},
		{"app.version", "0123456789abcdef0123456789abcdef01234567"},
		{"note", "ghp_0123456789abcdefghij"},
		{"url", "postgres://u:pw@h/db"},
		{"plain", "hello"},
		{"jwt", "eyJhbGciOiJI.eyJzdWIiOiIx.sig"},
		{"SHA", "0123456789abcdef0123456789abcdef"},
	}
	for _, c := range cases {
		if envsensitive.Name(c.k) != envredact.SensitiveName(c.k) {
			t.Errorf("name mismatch for %q", c.k)
		}
		if envsensitive.Value(c.k, c.v) != envredact.SensitiveValue(c.k, c.v) {
			t.Errorf("value mismatch for %q", c.k)
		}
	}
	if !envsensitive.Name("DB_PASSWORD") || !envsensitive.Value("note", "ghp_0123456789abcdefghij") || envsensitive.Value("SHA", "0123456789abcdef0123456789abcdef") {
		t.Error("unexpected classification")
	}
}
