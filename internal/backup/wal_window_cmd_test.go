package backup

import (
	"strings"
	"testing"
)

// An idle database sits on a segment boundary, and the segment after it is
// never archived, so the window must wait for the one holding the last byte.
func TestPGNowAndWALFileCmd_NamesLastWrittenSegment(t *testing.T) {
	sql := strings.Join(pgNowAndWALFileCmd, " ")
	if !strings.Contains(sql, "pg_wal_lsn_diff(pg_current_wal_lsn(), '0/0') - 1") {
		t.Fatalf("wal file query must step back one byte from the current lsn: %s", sql)
	}
	if strings.Contains(sql, "pg_walfile_name(pg_current_wal_lsn())") {
		t.Fatalf("wal file query names the unwritten segment at a boundary: %s", sql)
	}
}
