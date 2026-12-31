package slowquery

import (
	"strings"
	"testing"
)

func TestGroup_MergesByShapeOrderedByTotalTime(t *testing.T) {
	got := Group([]Entry{
		{DurationMs: 900, Query: "SELECT * FROM a WHERE id = 1"},
		{DurationMs: 600, Query: "SELECT * FROM t2 WHERE name = 'bob' AND n IN (1, 2)"},
		{DurationMs: 500, Query: "SELECT *  FROM t2 WHERE name = 'al''ice' AND n IN (3,4,5);"},
	}, Postgres)
	if len(got) != 2 || got[0].Count != 2 || got[0].TotalMs != 1100 || got[0].MaxMs != 600 {
		t.Fatalf("groups = %+v", got)
	}
	if want := "SELECT * FROM t2 WHERE name = ? AND n IN (?)"; got[0].Query != want {
		t.Errorf("shape = %q, want %q", got[0].Query, want)
	}
}

func TestNormalize_NoLiteralSurvives(t *testing.T) {
	cases := []struct {
		d     Dialect
		query string
	}{
		{Postgres, `SELECT 'C:\', 'CANARY'`},
		{Postgres, `SELECT E'a\'CANARY'`},
		{Postgres, `SELECT $x$CANARY$x$ /* 'CANARY' */ -- CANARY`},
		{Postgres, `SELECT 'CANARY unterminated`},
		{MySQL, `SELECT "a\"CANARY", 'b\'CANARY' # CANARY`},
	}
	for _, c := range cases {
		if got := Normalize(c.query, c.d); strings.Contains(got, "CANARY") {
			t.Errorf("Normalize(%q) = %q, leaks a literal", c.query, got)
		}
	}
	if got := Normalize(`SELECT "col1" FROM t WHERE x = $1`, Postgres); got != `SELECT "col1" FROM t WHERE x = ?` {
		t.Errorf("identifier handling = %q", got)
	}
}
