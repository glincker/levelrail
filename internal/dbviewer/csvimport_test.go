package dbviewer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestCSVImport_PostgresMatchesAndInsertsInOneStatement(t *testing.T) {
	f := &editExec{outs: []string{pgMeta, "inserted\n2\n"}}
	tg := editTarget(DialectPostgres, f)
	p, err := tg.PlanCSVImport(context.Background(), "public", "users",
		CSVImport{CSV: "\ufeffID,name,slug,extra\n1,\"x'); DROP TABLE t; -- \\\",s,e\n2,,s,e\n"})
	if err != nil {
		t.Fatal(err)
	}
	// slug is generated and extra is unknown, so neither is filled.
	if p.Mapping["ID"] != "id" || p.Mapping["name"] != "name" || p.Mapping["slug"] != "" || p.Mapping["extra"] != "" || p.Rows != 2 {
		t.Fatalf("plan = %+v", p)
	}
	n, err := tg.ApplyCSVImport(context.Background(), p)
	if err != nil || n != 2 {
		t.Fatalf("inserted = %d, err = %v", n, err)
	}
	want := `INSERT INTO "public"."users" ("id", "name") OVERRIDING SYSTEM VALUE VALUES` + "\n" +
		`('1', E'x''); DROP TABLE t; -- \\'),` + "\n('2', NULL)\nRETURNING 1"
	script := f.scripts[1]
	if !strings.Contains(script, want) {
		t.Errorf("script = %s\nwant %s", script, want)
	}
	if b, c := strings.Index(script, "BEGIN;"), strings.Index(script, "COMMIT;"); b < 0 || c < strings.Index(script, want) || b > strings.Index(script, want) {
		t.Error("the insert must run inside the transaction")
	}
}

func TestCSVImport_MySQL(t *testing.T) {
	meta := mysqlMeta([4]string{"id", "f", "", "int"}, [4]string{"raw", "f", "", "blob"}, [4]string{"note", "f", "", "text"})
	f := &editExec{outs: []string{meta, `<resultset><row><field name="inserted">1</field></row></resultset>`}}
	tg := editTarget(DialectMySQL, f)
	// The table has no primary key: rows can be added, they just cannot be edited.
	p, err := tg.PlanCSVImport(context.Background(), "app", "t",
		CSVImport{CSV: "7;\n", Delimiter: ";", NoHeader: true, EmptyText: true, Columns: map[string]string{"1": "id", "2": "note"}})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := tg.ApplyCSVImport(context.Background(), p); err != nil || n != 1 {
		t.Fatalf("inserted = %d, err = %v", n, err)
	}
	if s := f.scripts[1]; !strings.Contains(s, "VALUES\n('7', '');\nSELECT ROW_COUNT()") || !strings.Contains(s, "START TRANSACTION;") {
		t.Errorf("script = %s", s)
	}
}

func TestCSVImport_Refusals(t *testing.T) {
	t.Setenv(EnvCSVImportMaxRows, "2")
	for name, in := range map[string]CSVImport{
		"generated column":  {CSV: "a\n1\n", Columns: map[string]string{"a": "slug"}},
		"unknown column":    {CSV: "a\n1\n", Columns: map[string]string{"a": "nope"}},
		"column used twice": {CSV: "a,b\n1,2\n", Columns: map[string]string{"a": "id", "b": "id"}},
		"not in the file":   {CSV: "a\n1\n", Columns: map[string]string{"z": "id"}},
		"duplicate header":  {CSV: "id,id\n1,2\n"},
		"too many columns":  {CSV: strings.Repeat("1,", csvMaxColumns) + "1\n", NoHeader: true},
		"too many matches":  {CSV: "a\n1\n", Columns: map[string]string{"a": "id", "b": ""}},
		"uneven rows":       {CSV: "id,name\n1\n"},
		"too many rows":     {CSV: "id\n1\n2\n3\n"},
		"no rows":           {CSV: "id\n"},
		"not text":          {CSV: "id\n\xff\n"},
		"zero byte":         {CSV: "id\n\x00\n"},
		"delimiter":         {CSV: "id\n1\n", Delimiter: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			tg := editTarget(DialectPostgres, &editExec{outs: []string{pgMeta}})
			if _, err := tg.PlanCSVImport(context.Background(), "public", "users", in); !errors.Is(err, ErrNotAllowed) {
				t.Fatalf("err = %v, want ErrNotAllowed", err)
			}
		})
	}
	tg := editTarget(DialectPostgres, &editExec{outs: []string{pgMeta}})
	p, err := tg.PlanCSVImport(context.Background(), "public", "users", CSVImport{CSV: "x\n1\n"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tg.ApplyCSVImport(context.Background(), p); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("no matched column: err = %v", err)
	}
}

func TestCSVImport_DatabaseRefusalKeepsItsMessage(t *testing.T) {
	f := &editExec{outs: []string{pgMeta, ""}, fail: &docker.ExecExitError{ExitCode: 3, Stderr: "ERROR:  duplicate key value\n"}}
	tg := editTarget(DialectPostgres, f)
	p, err := tg.PlanCSVImport(context.Background(), "public", "users", CSVImport{CSV: "id\n1\n"})
	if err != nil {
		t.Fatal(err)
	}
	var qe *QueryError
	if _, err := tg.ApplyCSVImport(context.Background(), p); !errors.As(err, &qe) || !strings.Contains(qe.Message, "duplicate key") {
		t.Fatalf("err = %v", err)
	}
}

func TestCSVImport_NoResultIsAnUnknownOutcome(t *testing.T) {
	for _, d := range []Dialect{DialectPostgres, DialectMySQL} {
		meta := pgMeta
		if d == DialectMySQL {
			meta = mysqlMeta([4]string{"id", "t", "", "int"})
		}
		tg := editTarget(d, &editExec{outs: []string{meta, ""}})
		p, err := tg.PlanCSVImport(context.Background(), "app", "users", CSVImport{CSV: "id\n1\n"})
		if err != nil {
			t.Fatal(err)
		}
		if n, err := tg.ApplyCSVImport(context.Background(), p); !errors.Is(err, ErrOutcomeUnknown) {
			t.Errorf("%s: inserted = %d, err = %v, want ErrOutcomeUnknown", d, n, err)
		}
	}
}
