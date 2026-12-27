package diagnose

import (
	"strings"
	"testing"
)

func TestEnvTypo(t *testing.T) {
	tests := []struct {
		name    string
		missing string
		keys    []string
		want    string
	}{
		{"deleted letter", "DATABASE_URL", []string{"DATABSE_URL", "PORT"}, "DATABSE_URL"},
		{"extra letter", "DATABASE_URL", []string{"DATABASE_URLS"}, "DATABASE_URLS"},
		{"swapped letters", "DATABASE_URL", []string{"DATABAES_URL"}, "DATABAES_URL"},
		{"wrong letter", "SECRET_KEY", []string{"SECRET_KEI"}, "SECRET_KEI"},
		{"keeps configured spelling", "API_TOKEN", []string{"api_tken"}, "api_tken"},
		{"two candidates", "DATABASE_URL", []string{"DATABSE_URL", "DATABASE_URI"}, ""},
		{"two edits", "DATABASE_URL", []string{"DATBSE_URL"}, ""},
		{"unrelated", "DATABASE_URL", []string{"REDIS_URL"}, ""},
		{"numbered sibling", "SMTP_HOST2", []string{"SMTP_HOST1"}, ""},
		{"missing number", "SMTP_HOST", []string{"SMTP_HOST2"}, ""},
		{"too short", "PORT", []string{"PORTS"}, ""},
		{"no keys", "DATABASE_URL", nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := envTypo(tc.missing, tc.keys); got != tc.want {
				t.Fatalf("envTypo(%q, %v) = %q, want %q", tc.missing, tc.keys, got, tc.want)
			}
		})
	}
}

func TestEnvTypoInMissingEnvCause(t *testing.T) {
	in := Input{RecentLogLines: logs("Error: DATABASE_URL is not set"), Facts: Facts{EnvKeys: []string{"DATABSE_URL"}}}
	c := findCause(Analyze(in), CauseMissingEnv)
	if c == nil || !strings.Contains(c.Explanation, "DATABASE_URL is missing. You have DATABSE_URL") {
		t.Fatalf("expected typo note, got %+v", c)
	}
	in.Facts.EnvKeys = []string{"PORT"}
	c = findCause(Analyze(in), CauseMissingEnv)
	if c == nil || strings.Contains(c.Explanation, "typo") {
		t.Fatalf("expected no typo note, got %+v", c)
	}
}
