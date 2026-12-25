package dbviewer

import (
	"context"
	"errors"
	"io"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// editExec answers each exec in turn and keeps the scripts it was sent.
type editExec struct {
	outs    []string
	fail    error
	scripts []string
}

type endError struct {
	io.Reader
	err error
}

func (e endError) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	if errors.Is(err, io.EOF) && e.err != nil {
		err = e.err
	}
	return n, err
}

func (f *editExec) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(in)
	i := len(f.scripts)
	f.scripts = append(f.scripts, string(b))
	var err error
	if i == len(f.outs)-1 {
		err = f.fail
	}
	return io.NopCloser(endError{strings.NewReader(f.outs[i]), err}), nil
}

func ptr(s string) *string { return &s }

const (
	pgMeta = "attname,pk,generated,identity,kind,refs\nid,t,,a,r,public.orders\nname,f,,,r,public.orders\nslug,f,s,,r,public.orders\n"
	myRow  = `<row><field name="a">%n</field><field name="b">%pk</field><field name="c">%x</field><field name="d">%t</field><field name="e">BASE TABLE</field><field name="f">YES</field><field name="g"></field></row>`
)

func mysqlMeta(rows ...[4]string) string {
	out := "<resultset>"
	for _, r := range rows {
		out += strings.NewReplacer("%n", r[0], "%pk", r[1], "%x", r[2], "%t", r[3]).Replace(myRow)
	}
	return out + "</resultset>"
}

func editTarget(d Dialect, f *editExec) Target {
	return Target{Exec: f, ContainerID: "c", Dialect: d, Limits: LimitsFromEnv(func(string) (string, bool) { return "", false })}
}

func TestRowEdit_PostgresAppliesAndReverses(t *testing.T) {
	hostile := `x'; DROP TABLE t; -- \'` + "\n\\! id"
	f := &editExec{outs: []string{pgMeta, "rows\n" + `"[[""1"",""new"",""new""],[""2"",""bob"",""bob""],[""9"",""eve"",""eve""]]"` + "\n"}}
	tg := editTarget(DialectPostgres, f)
	p, err := tg.PlanRowEdit(context.Background(), "public", "users", []RowChange{
		{Op: RowUpdate, Original: map[string]*string{"id": ptr("1"), "name": nil, "slug": ptr("")}, Values: map[string]*string{"name": &hostile}},
		{Op: RowDelete, Original: map[string]*string{"id": ptr("2"), "name": ptr("bob"), "slug": ptr("bob")}},
		{Op: RowInsert, Values: map[string]*string{"name": ptr("eve")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantUpdate := `UPDATE "public"."users" SET "name" = E'x''; DROP TABLE t; -- \\''\n\\! id' WHERE "id" = '1' AND pg_catalog.format('%s', "id") COLLATE "C" = '1'` +
		` AND "name" IS NULL AND "slug" IS NOT NULL AND pg_catalog.format('%s', "slug") COLLATE "C" = ''`
	if p.Statements[0] != wantUpdate {
		t.Errorf("update =\n%s\nwant\n%s", p.Statements[0], wantUpdate)
	}
	if p.ReferencedBy != "public.orders" || len(f.scripts) != 1 {
		t.Errorf("referenced by %q, execs %d", p.ReferencedBy, len(f.scripts))
	}
	undo, err := tg.ApplyRowEdit(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	script := f.scripts[1]
	if strings.Count(script, "BEGIN;") != 1 || strings.Count(script, "COMMIT;") != 1 || strings.Count(script, "IF lr_n <> 1 THEN RAISE") != 3 {
		t.Errorf("script is not one guarded transaction:\n%s", script)
	}
	want := []RowChange{
		{Op: RowDelete, Original: map[string]*string{"id": ptr("9"), "name": ptr("eve"), "slug": ptr("eve")}},
		{Op: RowInsert, Values: map[string]*string{"id": ptr("2"), "name": ptr("bob")}},
		{Op: RowUpdate, Original: map[string]*string{"id": ptr("1"), "name": ptr("new"), "slug": ptr("new")}, Values: map[string]*string{"name": nil}},
	}
	if !reflect.DeepEqual(undo, want) {
		t.Errorf("undo = %+v", undo)
	}
	f.outs = append(f.outs, pgMeta)
	back, err := tg.PlanRowEdit(context.Background(), "public", "users", undo)
	if err != nil || !strings.Contains(back.Statements[1], `("id", "name") OVERRIDING SYSTEM VALUE VALUES ('2', 'bob')`) {
		t.Errorf("undo plan = %v, err = %v", back.Statements, err)
	}
}

func TestRowEdit_MySQLGuardsEveryRow(t *testing.T) {
	meta := mysqlMeta([4]string{"id", "t", "auto_increment", "int"}, [4]string{"name", "f", "", "varchar"})
	row := func(id, name string) string {
		return `<resultset><row><field name="id">` + id + `</field><field name="name">` + name + `</field></row></resultset>`
	}
	f := &editExec{outs: []string{meta, `<?xml version="1.0"?>` + row("1", "new") + `<?xml version="1.0"?>` + row("7", "eve")}}
	tg := editTarget(DialectMySQL, f)
	p, err := tg.PlanRowEdit(context.Background(), "app", "users", []RowChange{
		{Op: RowUpdate, Original: map[string]*string{"id": ptr("1"), "name": ptr("Old")}, Values: map[string]*string{"name": ptr(`a\' OR 1=1`)}},
		{Op: RowInsert, Values: map[string]*string{"name": ptr("eve")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	undo, err := tg.ApplyRowEdit(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	script := f.scripts[1]
	for _, want := range []string{
		"START TRANSACTION;\nSELECT COUNT(*) INTO @lr_n FROM `app`.`users` WHERE `id` = '1' AND ", " FOR UPDATE;\n" + mysqlRowGuard + "UPDATE ",
		"CAST(CAST(`name` AS CHAR) AS BINARY) = CAST('Old' AS BINARY)", "SET `name` = _utf8mb4 X'615c27204f5220313d31'",
		"SET @lr_id = LAST_INSERT_ID();\nSELECT COUNT(*) INTO @lr_n FROM `app`.`users` WHERE `id` = @lr_id;\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script misses %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, `\`) || !strings.HasSuffix(script, "COMMIT;\n") {
		t.Errorf("script = %s", script)
	}
	if len(undo) != 2 || undo[0].Op != RowDelete || *undo[0].Original["id"] != "7" || *undo[1].Values["name"] != "Old" {
		t.Errorf("undo = %+v", undo)
	}
}

func TestRowEdit_FailuresAreNotReportedAsApplied(t *testing.T) {
	cases := []struct {
		name string
		d    Dialect
		fail error
		want error
	}{
		{"postgres conflict", DialectPostgres, &docker.ExecExitError{ExitCode: 3, Stderr: "psql:<stdin>:9: ERROR:  levelrail_row_changed\n"}, ErrRowChanged},
		{"mysql conflict", DialectMySQL, &docker.ExecExitError{ExitCode: 1, Stderr: "ERROR 1242 (21000) at line 5: Subquery returns more than 1 row\n"}, ErrRowChanged},
		{"psql lost its server", DialectPostgres, &docker.ExecExitError{ExitCode: 2, Stderr: "psql:<stdin>:9: FATAL:  terminating connection due to administrator command\npsql:<stdin>:9: server closed the connection unexpectedly\npsql:<stdin>:9: error: connection to server was lost\n"}, ErrOutcomeUnknown},
		{"psql killed", DialectPostgres, &docker.ExecExitError{ExitCode: 137}, ErrOutcomeUnknown},
		{"mysql lost its server", DialectMySQL, &docker.ExecExitError{ExitCode: 1, Stderr: "ERROR 2013 (HY000) at line 9: Lost connection to MySQL server during query\n"}, ErrOutcomeUnknown},
		{"mysql killed", DialectMySQL, &docker.ExecExitError{ExitCode: 137}, ErrOutcomeUnknown},
		{"mysql session killed", DialectMariaDB, &docker.ExecExitError{ExitCode: 1, Stderr: "ERROR 1927 (70100) at line 9: Connection was killed\n"}, ErrOutcomeUnknown},
		{"lost connection", DialectPostgres, io.ErrUnexpectedEOF, io.ErrUnexpectedEOF},
		{"lost connection leaves the commit in doubt", DialectPostgres, io.ErrUnexpectedEOF, ErrOutcomeUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := pgMeta
			if tc.d != DialectPostgres {
				meta = mysqlMeta([4]string{"id", "t", "", "int"}, [4]string{"name", "f", "", "varchar"}, [4]string{"slug", "f", "", "varchar"})
			}
			tg := editTarget(tc.d, &editExec{outs: []string{meta, ""}, fail: tc.fail})
			p, err := tg.PlanRowEdit(context.Background(), "public", "users", []RowChange{{Op: RowDelete, Original: map[string]*string{"id": ptr("1"), "name": nil, "slug": nil}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tg.ApplyRowEdit(context.Background(), p); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRowEdit_Refusals(t *testing.T) {
	full := map[string]*string{"id": ptr("1"), "name": ptr("a"), "slug": ptr("a")}
	set := func(col string) map[string]*string { return map[string]*string{col: ptr("v")} }
	noKey := strings.ReplaceAll(pgMeta, "id,t", "id,f")
	cases := []struct {
		name, schema, meta string
		changes            []RowChange
		want               error
	}{
		{"no changes", "public", pgMeta, nil, ErrNotAllowed},
		{"system schema", "pg_catalog", pgMeta, []RowChange{{Op: RowDelete, Original: full}}, ErrNotAllowed},
		{"no primary key", "public", noKey, []RowChange{{Op: RowDelete, Original: full}}, ErrNotAllowed},
		{"view", "public", strings.ReplaceAll(pgMeta, ",r,", ",v,"), []RowChange{{Op: RowDelete, Original: full}}, ErrNotAllowed},
		{"missing original", "public", pgMeta, []RowChange{{Op: RowDelete, Original: set("id")}}, ErrNotAllowed},
		{"unknown column", "public", pgMeta, []RowChange{{Op: RowUpdate, Original: full, Values: set(`x" = 1; --`)}}, ErrNotFound},
		{"generated column", "public", pgMeta, []RowChange{{Op: RowUpdate, Original: full, Values: set("slug")}}, ErrNotAllowed},
		{"same row twice", "public", pgMeta, []RowChange{{Op: RowUpdate, Original: full, Values: set("name")}, {Op: RowDelete, Original: full}}, ErrNotAllowed},
		{"unknown op", "public", pgMeta, []RowChange{{Op: "truncate"}}, ErrNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := editTarget(DialectPostgres, &editExec{outs: []string{tc.meta}}).PlanRowEdit(context.Background(), tc.schema, "users", tc.changes)
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRowEdit_PostgresScriptHardening(t *testing.T) {
	bare := regexp.MustCompile(`(^|[^.\w])(format|to_jsonb|jsonb_build_array|set_config|current_setting)\(`)
	for _, external := range []bool{false, true} {
		f := &editExec{outs: []string{pgMeta, "rows\n[]\n"}}
		tg := editTarget(DialectPostgres, f)
		tg.External = external
		p, err := tg.PlanRowEdit(context.Background(), "public", "users", []RowChange{{Op: RowDelete, Original: map[string]*string{"id": ptr("1"), "name": nil, "slug": nil}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tg.ApplyRowEdit(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		before, _, _ := strings.Cut(f.scripts[1], "BEGIN;")
		for _, set := range []string{"log_min_messages = panic;", "log_min_error_statement = panic;", "log_min_duration_statement = -1;", "log_statement = 'none';", "log_error_verbosity = terse;"} {
			// An external login may lack the right, and the failed SET would refuse every edit.
			if strings.Contains(before, "SET "+set) == external {
				t.Errorf("external %v: SET %s in %q", external, set, before)
			}
		}
		for _, script := range f.scripts {
			if m := bare.FindString(script); m != "" {
				t.Errorf("%q can be shadowed by a function in the database:\n%s", m, script)
			}
		}
	}
}

func TestRowEdit_MySQLBoundsWaits(t *testing.T) {
	for _, d := range []Dialect{DialectMySQL, DialectMariaDB} {
		tg := editTarget(d, nil)
		tg.Limits.Timeout = 7 * time.Second
		script := tg.mysqlEditScript(RowEditPlan{})
		if !strings.Contains(script, "SET SESSION lock_wait_timeout=7;\n") {
			t.Errorf("%s: metadata lock wait is not bounded:\n%s", d, script)
		}
		if strings.Contains(script, "SET SESSION max_statement_time=7.000;\n") != (d == DialectMariaDB) {
			t.Errorf("%s: max_statement_time:\n%s", d, script)
		}
	}
}

// ctxExec blocks until its context ends, or answers at once with the context's own error.
type ctxExec struct{ block bool }

func (e ctxExec) ExecWithInput(ctx context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	if e.block {
		<-ctx.Done()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader("rows\n[]\n")), nil
}

func TestRowEdit_CancelAndTimeout(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	tg := Target{Exec: ctxExec{}, Dialect: DialectPostgres, Limits: Limits{Timeout: time.Second, MaxRows: 1, MaxBytes: 1024}}
	if _, err := tg.ApplyRowEdit(gone, RowEditPlan{}); err != nil {
		t.Errorf("a caller that left stopped the edit: %v", err)
	}
	tg.Exec, tg.Limits.Timeout = ctxExec{block: true}, time.Millisecond-timeoutMargin
	if _, err := tg.ApplyRowEdit(context.Background(), RowEditPlan{}); !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, ErrTimeout) {
		t.Errorf("err = %v, want outcome unknown after a timeout", err)
	}
}

// A deleted row comes back unless it held binary data, and the plan says so before it is applied.
func TestRowEdit_MySQLDeleteWithBlobColumn(t *testing.T) {
	meta := mysqlMeta([4]string{"id", "t", "", "int"}, [4]string{"doc", "f", "", "blob"})
	for _, tc := range []struct {
		name   string
		doc    *string
		noUndo bool
	}{{"empty blob", nil, false}, {"blob with data", ptr("x"), true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &editExec{outs: []string{meta, "", meta}}
			tg := editTarget(DialectMySQL, f)
			p, err := tg.PlanRowEdit(context.Background(), "app", "docs", []RowChange{{Op: RowDelete, Original: map[string]*string{"id": ptr("1"), "doc": tc.doc}}})
			if err != nil {
				t.Fatal(err)
			}
			undo, err := tg.ApplyRowEdit(context.Background(), p)
			if err != nil {
				t.Fatal(err)
			}
			if p.NoUndo != tc.noUndo || (len(undo) == 0) != tc.noUndo {
				t.Fatalf("NoUndo = %v, undo = %+v", p.NoUndo, undo)
			}
			if tc.noUndo {
				return
			}
			if back, err := tg.PlanRowEdit(context.Background(), "app", "docs", undo); err != nil || !strings.HasSuffix(back.Statements[0], "(`id`, `doc`) VALUES ('1', NULL)") {
				t.Errorf("undo plan = %v, err = %v", back.Statements, err)
			}
		})
	}
}
