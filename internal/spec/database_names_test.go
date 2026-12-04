package spec

import (
	"strings"
	"testing"
)

func TestCheckDatabaseNameForEngine(t *testing.T) {
	for _, bad := range []string{"pg-docs", "PGx", "documentdb", "citus1", "internal_role_a", "public", "none", strings.Repeat("a", 64)} {
		if CheckDatabaseNameForEngine(EngineDocumentDB, bad) == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	for _, ok := range []string{"docs", "my-pg", "publica", strings.Repeat("a", 63)} {
		if err := CheckDatabaseNameForEngine(EngineDocumentDB, ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	if err := CheckDatabaseNameForEngine(EnginePostgres, "pg-docs"); err != nil {
		t.Errorf("other engines are unaffected: %v", err)
	}
}
