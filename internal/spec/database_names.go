package spec

import (
	"fmt"
	"slices"
	"strings"
)

// maxDocumentDBUserBytes is the Postgres identifier limit the DocumentDB image enforces.
const maxDocumentDBUserBytes = 63

var (
	documentDBReservedPrefixes = []string{"documentdb", "citus", "pg", "internal_role"}
	documentDBReservedNames    = []string{"public", "none"}
)

// CheckDatabaseNameForEngine rejects names the engine would refuse only after boot.
// A database's name is also its admin username.
func CheckDatabaseNameForEngine(engine, name string) error {
	// ref: d6b18ead9deb
	if engine != EngineDocumentDB {
		return nil
	}
	lower := strings.ToLower(name)
	if len(name) > maxDocumentDBUserBytes {
		return fmt.Errorf("documentdb database name %q is longer than %d bytes", name, maxDocumentDBUserBytes)
	}
	if slices.Contains(documentDBReservedNames, lower) {
		return fmt.Errorf("documentdb reserves the name %q: choose another database name", name)
	}
	for _, p := range documentDBReservedPrefixes {
		if strings.HasPrefix(lower, p) {
			return fmt.Errorf("documentdb reserves names starting with %q: choose another database name than %q", p, name)
		}
	}
	return nil
}
