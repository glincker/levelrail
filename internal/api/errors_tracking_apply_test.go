package api

import "testing"

func TestDSNIsOurs(t *testing.T) {
	base := "https://deploy.example.com/api/v1/sentry/1"
	tests := []struct {
		dsn  string
		want bool
	}{
		{"https://key@deploy.example.com/api/v1/sentry/1", true},
		{"https://key@o1.ingest.sentry.io/2", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := dsnIsOurs(tc.dsn, base); got != tc.want {
			t.Errorf("dsnIsOurs(%q) = %v, want %v", tc.dsn, got, tc.want)
		}
	}
}
