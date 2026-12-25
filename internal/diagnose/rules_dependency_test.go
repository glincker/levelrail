package diagnose

import (
	"slices"
	"strings"
	"testing"
)

func connectField(c *Cause) string {
	for _, f := range c.Fixes {
		if f.Kind == FixManual && len(f.Changes) == 1 && strings.HasPrefix(f.Changes[0].Field, ConnectionFieldPrefix) {
			return f.Changes[0].Field
		}
	}
	return ""
}

func findCause(causes []Cause, code string) *Cause {
	i := slices.IndexFunc(causes, func(c Cause) bool { return c.Code == code })
	if i < 0 {
		return nil
	}
	return &causes[i]
}

func TestDependencyUnreachable(t *testing.T) {
	tests := []struct {
		name, log, wantAt, wantField string
		keys                         []string
	}{
		{"node localhost", "Error: connect ECONNREFUSED 127.0.0.1:5432", "127.0.0.1:5432", "connection.DATABASE_URL", nil},
		{"go redis", "dial tcp [::1]:6379: connect: connection refused", "::1:6379", "connection.REDIS_URL", nil},
		{"dns", "Error: getaddrinfo ENOTFOUND db", "a database at db because the host name did not resolve", "connection.DATABASE_URL", nil},
		{"python", `connection to server at "localhost" (127.0.0.1), port 5432 failed: Connection refused`, "localhost means", "connection.DATABASE_URL", nil},
		{"keeps the app's name", "MongoNetworkError: connect ECONNREFUSED 10.0.0.5:27017", "10.0.0.5:27017", "connection.MONGO_URI", []string{"MONGO_URI"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{Port: 3000, HasExit: true, ExitCode: 1, EnvKeys: tc.keys}})
			if len(causes) == 0 || causes[0].Code != CauseDependencyUnreachable {
				t.Fatalf("causes = %v, want the dependency cause first", codes(causes))
			}
			if !strings.Contains(causes[0].Explanation, tc.wantAt) {
				t.Errorf("explanation %q lacks %q", causes[0].Explanation, tc.wantAt)
			}
			if got := connectField(&causes[0]); got != tc.wantField {
				t.Errorf("field = %q, want %q", got, tc.wantField)
			}
			if findCause(causes, CauseHealthcheckFail) != nil {
				t.Errorf("causes = %v, a database line is not a health check failure", codes(causes))
			}
		})
	}
}

func TestDependencyIgnoresOtherFailures(t *testing.T) {
	tests := []struct {
		name string
		in   Input
	}{
		{"own port", Input{RecentLogLines: logs("readiness probe: dial tcp 127.0.0.1:3000: connect: connection refused"), Facts: Facts{Port: 3000}}},
		{"unrelated host", Input{RecentLogLines: logs("getaddrinfo ENOTFOUND api.example.com")}},
		{"platform probe condition", Input{Conditions: []ConditionInput{{Type: "Ready", Status: "False", Message: "readiness probe: dial tcp 127.0.0.1:32768: connect: connection refused"}}}},
		{"build", Input{RecentLogLines: logs("connect ECONNREFUSED 127.0.0.1:5432"), Facts: Facts{BuildFailed: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if c := findCause(Analyze(tc.in), CauseDependencyUnreachable); c != nil {
				t.Fatalf("unexpected cause: %s", c.Explanation)
			}
		})
	}
	own := Analyze(tests[0].in)
	if c := findCause(own, CauseHealthcheckFail); c == nil || !strings.Contains(c.Explanation, "nothing accepted the connection") {
		t.Fatalf("own port refusal changed: %v", codes(own))
	}
}

func TestMissingDatabaseURLOffersConnect(t *testing.T) {
	c := findCause(Analyze(Input{RecentLogLines: logs("Error: DATABASE_URL is not set")}), CauseMissingEnv)
	if c == nil || c.Fixes[0].Kind != FixInput || connectField(c) != "connection.DATABASE_URL" {
		t.Fatalf("cause = %+v, want set then connect", c)
	}
	other := findCause(Analyze(Input{RecentLogLines: logs("Error: API_KEY is not set")}), CauseMissingEnv)
	if other == nil || connectField(other) != "" {
		t.Fatalf("cause = %+v, want no connect fix for a non database variable", other)
	}
}
