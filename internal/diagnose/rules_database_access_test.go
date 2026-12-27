package diagnose

import (
	"strings"
	"testing"
)

func TestDatabaseAccess(t *testing.T) {
	tests := []struct{ name, log, code, field string }{
		{"postgres login", `FATAL: password authentication failed for user "app"`, CauseDatabaseAuthFailed, "connection.DATABASE_URL"},
		{"postgres database", `FATAL: database "shop" does not exist`, CauseDatabaseMissing, "connection.DATABASE_URL"},
		{"postgres tls", `FATAL: no pg_hba.conf entry for host "10.0.0.2", user "app", database "shop", no encryption`, CauseDatabaseTLSRequired, "connection.DATABASE_URL"},
		{"mysql login", `ERROR 1045 (28000): Access denied for user 'app'@'172.18.0.3' (using password: YES)`, CauseDatabaseAuthFailed, "connection.DATABASE_URL"},
		{"mysql database", `ERROR 1049 (42000): Unknown database 'shop'`, CauseDatabaseMissing, "connection.DATABASE_URL"},
		{"mysql tls", `Connections using insecure transport are prohibited while --require_secure_transport=ON.`, CauseDatabaseTLSRequired, "connection.DATABASE_URL"},
		{"mongo login", `MongoServerError: Authentication failed.`, CauseDatabaseAuthFailed, "connection.MONGODB_URL"},
		{"redis login", `ReplyError: WRONGPASS invalid username-password pair or user is disabled.`, CauseDatabaseAuthFailed, "connection.REDIS_URL"},
		{"redis database", `ReplyError: ERR DB index is out of range`, CauseDatabaseMissing, "connection.REDIS_URL"},
		{"secret in line", `postgres://app:s3cr3tpw@db:5432/shop: password authentication failed for user "app"`, CauseDatabaseAuthFailed, "connection.DATABASE_URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{HasExit: true, ExitCode: 1}})
			if len(causes) == 0 || causes[0].Code != tc.code {
				t.Fatalf("causes = %v, want %s first", codes(causes), tc.code)
			}
			if got := connectField(&causes[0]); got != tc.field {
				t.Errorf("field = %q, want %q", got, tc.field)
			}
			for _, e := range causes[0].Evidence {
				if strings.Contains(e.Excerpt, "s3cr3tpw") {
					t.Errorf("evidence leaks a secret: %q", e.Excerpt)
				}
			}
		})
	}
}
