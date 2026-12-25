package backup

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestLogicalInventoryIgnoresServerStatementTimeout(t *testing.T) {
	_, inventory, err := logicalCmds(store.EnginePostgres)
	if err != nil {
		t.Fatal(err)
	}
	if cmd := strings.Join(inventory, " "); !strings.Contains(cmd, `PGOPTIONS="-c statement_timeout=0" exec psql`) {
		t.Fatalf("cmd = %s", cmd)
	}
}
