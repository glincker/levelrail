package dbschema

import (
	"strings"
	"testing"
)

func enumSnap(labels ...string) Snapshot {
	return Snapshot{Enums: []Enum{{Schema: "public", Name: "mood", Labels: labels}}}
}

func TestDiffEnums(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head  Snapshot
		kind, sql   string
		unsupported bool
	}{
		"added":            {Snapshot{}, enumSnap("a", "it's"), ChangeAdded, `CREATE TYPE "public"."mood" AS ENUM ('a', 'it''s');`, false},
		"removed":          {enumSnap("a"), Snapshot{}, ChangeRemoved, `DROP TYPE "public"."mood";`, false},
		"label at the end": {enumSnap("a"), enumSnap("a", "c", "b"), ChangeChanged, "ALTER TYPE \"public\".\"mood\" ADD VALUE 'c' AFTER 'a';\nALTER TYPE \"public\".\"mood\" ADD VALUE 'b' AFTER 'c';", false},
		"label at start":   {enumSnap("b"), enumSnap("a", "b"), ChangeChanged, `ALTER TYPE "public"."mood" ADD VALUE 'a' BEFORE 'b';`, false},
		"label removed":    {enumSnap("a", "b"), enumSnap("a"), ChangeChanged, "-- unsupported change: type", true},
		"labels reordered": {enumSnap("a", "b"), enumSnap("b", "a"), ChangeChanged, "-- unsupported change: type", true},
	} {
		t.Run(name, func(t *testing.T) {
			r := Diff(tc.base, tc.head)
			if len(r.Changes) != 1 || r.Changes[0].Object != ObjectEnum || r.Changes[0].Kind != tc.kind || r.Changes[0].Unsupported != tc.unsupported {
				t.Fatalf("changes = %+v", r.Changes)
			}
			if !strings.Contains(r.SQL, tc.sql) {
				t.Errorf("SQL misses %q:\n%s", tc.sql, r.SQL)
			}
		})
	}
	if r := Diff(enumSnap("a"), enumSnap("a")); len(r.Changes) != 0 || r.SQL != "" {
		t.Errorf("equal enums differ: %+v", r)
	}
}

// A column may use the type, so it is created before the table and dropped after it.
func TestDiffEnumOrder(t *testing.T) {
	with := enumSnap("a")
	with.Tables = []Table{{Schema: "public", Name: "t", Columns: []Column{{Name: "m", Type: "public.mood"}}}}
	for _, tc := range []struct{ sql, first, second string }{
		{Diff(Snapshot{}, with).SQL, "CREATE TYPE", "CREATE TABLE"},
		{Diff(with, Snapshot{}).SQL, "DROP TABLE", "DROP TYPE"},
	} {
		if i, j := strings.Index(tc.sql, tc.first), strings.Index(tc.sql, tc.second); i < 0 || j < i {
			t.Errorf("%s must come before %s:\n%s", tc.first, tc.second, tc.sql)
		}
	}
}
