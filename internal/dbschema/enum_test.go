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

func TestDiffColumnToEnumCasts(t *testing.T) {
	snap := func(c Column) Snapshot {
		s := enumSnap("a")
		s.Enums = append(s.Enums, Enum{Schema: "App", Name: "Kind", Labels: []string{"x"}})
		c.Name, c.Nullable = "m", true
		s.Tables = []Table{{Schema: "public", Name: "t", Columns: []Column{c}}}
		return s
	}
	const pre = `ALTER TABLE "public"."t" ALTER COLUMN "m"`
	for name, tc := range map[string]struct {
		from, to Column
		want     string
	}{
		"text to enum": {Column{Type: "text"}, Column{Type: "public.mood"},
			pre + ` TYPE public.mood USING "m"::text::public.mood;` + dataLossNote + "\n"},
		"default is dropped first and set last": {Column{Type: "text", Default: "'a'::text"}, Column{Type: "public.mood", Default: "'a'::public.mood"},
			pre + " DROP DEFAULT;\n" + pre + ` TYPE public.mood USING "m"::text::public.mood;` + dataLossNote + "\n" + pre + " SET DEFAULT 'a'::public.mood;\n"},
		"quoted enum array": {Column{Type: "text[]"}, Column{Type: `"App"."Kind"[]`},
			pre + ` TYPE "App"."Kind"[] USING "m"::text[]::"App"."Kind"[];` + dataLossNote + "\n"},
		"enum to text needs no cast": {Column{Type: "public.mood"}, Column{Type: "text"}, pre + " TYPE text;" + dataLossNote + "\n"},
		"shorter varchar keeps the server's length check": {Column{Type: "character varying(9)"}, Column{Type: "character varying(3)"},
			pre + " TYPE character varying(3);" + dataLossNote + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Diff(snap(tc.from), snap(tc.to)).SQL; got != Header+"\n"+tc.want {
				t.Errorf("SQL =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}
