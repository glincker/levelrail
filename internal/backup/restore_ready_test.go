package backup

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// A probe the image's temporary init server can answer lets a restore start too early.
func TestReadyCmds_CannotPassDuringImageInit(t *testing.T) {
	for _, engine := range []string{store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB} {
		if script := readyCmds[engine][2]; !strings.Contains(script, "-h 127.0.0.1") {
			t.Errorf("%s probe must use TCP, the init server is socket only: %s", engine, script)
		}
	}
	for _, engine := range []string{store.EngineMongoDB, store.EngineClickHouse} {
		if script := readyCmds[engine][2]; !strings.HasPrefix(script, initDone) {
			t.Errorf("%s probe must wait for the init script to hand over PID 1: %s", engine, script)
		}
	}
}
