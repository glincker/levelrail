package api

import "testing"

func TestValidAppIcon(t *testing.T) {
	for icon, want := range map[string]bool{"": true, "redis": true, "next-js": true, "Redis": false, "-x": false, "a b": false} {
		if got := validAppIcon(icon); got != want {
			t.Errorf("validAppIcon(%q) = %v, want %v", icon, got, want)
		}
	}
}
