package backup

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRequireEmptyRestoreChecksAndNeverDrops(t *testing.T) {
	for name, script := range map[string]string{
		"mysql":   mysqlRequireEmpty(store.EngineMySQL, mysqlRestoreCmd)[2],
		"mariadb": mysqlRequireEmpty(store.EngineMariaDB, mariadbRestoreCmd)[2],
		"mongodb": mongoRequireEmpty[2],
	} {
		check, load := strings.Index(script, TargetNotEmptyMarker), strings.LastIndex(script, "exec ")
		if check < 0 || load < check {
			t.Errorf("%s: emptiness check must come before the load: %s", name, script)
		}
		for _, drop := range []string{"DROP DATABASE", "dropDatabase", "--drop"} {
			if strings.Contains(script, drop) {
				t.Errorf("%s: an import into an empty target must not use %q", name, drop)
			}
		}
	}
}
