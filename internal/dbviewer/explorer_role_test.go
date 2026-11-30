package dbviewer

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestCheck_LiteralAndQualifiedBypasses(t *testing.T) {
	tests := []struct {
		name string
		d    Dialect
		sql  string
	}{
		{"text search stat runs a query string", DialectPostgres, "select * from ts_stat('select 1::text::tsvector')"},
		{"text search rewrite runs a query string", DialectPostgres, "select ts_rewrite('a'::tsquery, 'select 1')"},
		{"table to xml on a catalog", DialectPostgres, "select table_to_xml('somecatalog', true, false, '')"},
		{"table to xml schema variant", DialectPostgres, "select table_to_xmlschema('t', true, false, '')"},
		{"query to xml", DialectPostgres, "select query_to_xml('select 1', true, false, '')"},
		{"cursor to xml", DialectPostgres, "select cursor_to_xml('c', 1, true, false, '')"},
		{"crosstab", DialectPostgres, "select * from crosstab('select 1') as x(a int)"},
		{"file reader inside a string", DialectPostgres, "select 'x' where 'pg_read_binary_file' = ''"},
		{"file reader inside a dollar quote", DialectPostgres, "select $q$ select pg_read_file('x') $q$"},
		{"schema qualified file reader", DialectPostgres, "select pg_catalog.pg_read_binary_file('x')"},
		{"quoted schema qualified file reader", DialectPostgres, `select "pg_catalog"."PG_READ_BINARY_FILE"('x')`},
		{"quoted catalog name", DialectPostgres, `select * from pg_catalog."pg_authid"`},
		{"upper case function", DialectPostgres, "SELECT TABLE_TO_XML('t', true, false, '')"},
		{"comment between qualifier and name", DialectPostgres, "select pg_catalog./* c */pg_read_file('x')"},
		{"catalog name in a nested string", DialectPostgres, "select ts_stat('select ''pg_authid''')"},
		{"mysql account table", DialectMySQL, "select * from mysql.user"},
		{"mysql account table quoted", DialectMySQL, "select * from `mysql` . `user`"},
		{"mysql file read in a string", DialectMySQL, `select "load_file"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Check(tt.d, tt.sql, false); !errors.Is(err, ErrDenied) {
				t.Fatalf("Check(%q) err = %v, want ErrDenied", tt.sql, err)
			}
		})
	}
	accepted := []struct {
		d   Dialect
		sql string
	}{
		{DialectPostgres, "select 'hello world', $$plain$$"},
		{DialectMySQL, "select user, name from users"},
		{DialectMySQL, "select * from app.user"},
	}
	for _, a := range accepted {
		if _, err := Check(a.d, a.sql, false); err != nil {
			t.Errorf("Check(%q) = %v, want accepted", a.sql, err)
		}
	}
}

func TestPostgresReadsUseExplorerRole(t *testing.T) {
	lim := Limits{Timeout: time.Second, MaxRows: 10, MaxBytes: 1 << 20, MaxCellBytes: 1 << 10}
	st := &dynStubExec{out: "a\n1\n"}
	tg := Target{Exec: st, Dialect: DialectPostgres, Limits: lim, SuperuserReads: SuperuserReadsRefuse}
	stmt, err := Check(DialectPostgres, "select 1 as a", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tg.Run(context.Background(), stmt, false); err != nil {
		t.Fatal(err)
	}
	script := st.cmd[2]
	if !strings.Contains(script, "-U "+ExplorerRole) || strings.Contains(script, `exec psql -X -q --no-password --csv -v ON_ERROR_STOP=1 -U "$POSTGRES_USER"`) {
		t.Errorf("read must run as the explorer role, cmd = %q", script)
	}
	if len(st.cmd) != 5 || st.cmd[4] != postgresEnsureExplorerRole || strings.Contains(st.input, "CREATE ROLE") {
		t.Errorf("role ensure must travel as an argument, never with caller SQL")
	}
	for _, want := range []string{"NOSUPERUSER", "pg_read_all_data", "REVOKE"} {
		if !strings.Contains(postgresEnsureExplorerRole, want) {
			t.Errorf("ensure SQL lacks %s", want)
		}
	}

	wst, err := Check(DialectPostgres, "update t set a = 1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tg.Run(context.Background(), wst, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(st.cmd, " "), ExplorerRole) || !strings.Contains(st.cmd[2], `-U "$POSTGRES_USER"`) {
		t.Errorf("writes keep the existing login, cmd = %q", st.cmd)
	}

	ext := Target{Exec: st, Dialect: DialectPostgres, Limits: lim, External: true, SuperuserReads: SuperuserReadsRefuse}
	if _, err := ext.Run(context.Background(), stmt, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.input, "rolsuper") || strings.Index(st.input, "rolsuper") > strings.Index(st.input, "DECLARE lr_cursor") {
		t.Errorf("external reads must refuse privileged logins before the statement, script = %q", st.input)
	}
}

// privStub plays a privileged login: it echoes the run's warn marker the way
// psql would, or fails like psql does when the refuse guard raises.
type privStub struct {
	dynStubExec
	fail error
}

var echoMark = regexp.MustCompile(`\\echo '([^']+)'`)

func (s *privStub) ExecWithInput(ctx context.Context, id string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	if _, err := s.dynStubExec.ExecWithInput(ctx, id, cmd, in); err != nil {
		return nil, err
	}
	if s.fail != nil {
		return nil, s.fail
	}
	mark := ""
	if m := echoMark.FindStringSubmatch(s.input); m != nil {
		mark = m[1]
	} else if len(cmd) == 6 {
		mark = cmd[5]
	}
	return io.NopCloser(strings.NewReader(mark + "\n" + s.out)), nil
}

func TestPrivilegedReadModes(t *testing.T) {
	lim := Limits{Timeout: time.Second, MaxRows: 10, MaxBytes: 1 << 20, MaxCellBytes: 1 << 10}
	stmt, err := Check(DialectPostgres, "select 1 as a", false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	t.Run("external superuser with warn returns rows and a warning", func(t *testing.T) {
		st := &privStub{dynStubExec: dynStubExec{out: "a\n1\n"}}
		res, err := Target{Exec: st, Dialect: DialectPostgres, Limits: lim, External: true}.Run(ctx, stmt, false)
		if err != nil || len(res.Rows) != 1 || len(res.Columns) != 1 || res.Columns[0] != "a" {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "superuser") {
			t.Fatalf("warnings = %q", res.Warnings)
		}
		if strings.Contains(st.input, "RAISE EXCEPTION") || strings.Index(st.input, "rolsuper") > strings.Index(st.input, "DECLARE lr_cursor") {
			t.Errorf("warn mode probes before the statement and never raises, script = %q", st.input)
		}
	})

	t.Run("external non-superuser with warn has no warning", func(t *testing.T) {
		st := &dynStubExec{out: "a\n1\n"}
		res, err := Target{Exec: st, Dialect: DialectPostgres, Limits: lim, External: true, SuperuserReads: SuperuserReadsWarn}.Run(ctx, stmt, false)
		if err != nil || len(res.Rows) != 1 || len(res.Warnings) != 0 {
			t.Fatalf("res = %+v err = %v", res, err)
		}
	})

	t.Run("external superuser with refuse returns the error and hint", func(t *testing.T) {
		st := &privStub{fail: &QueryError{Message: "levelrail: explorer reads need a non-superuser login"}}
		_, err := Target{Exec: st, Dialect: DialectPostgres, Limits: lim, External: true, SuperuserReads: SuperuserReadsRefuse}.Run(ctx, stmt, false)
		if err == nil {
			t.Fatal("refuse must fail the read")
		}
		if !strings.Contains(st.input, "RAISE EXCEPTION") || !strings.Contains(st.input, "register a read-only login") || strings.Contains(st.input, `\echo`) {
			t.Errorf("refuse mode must raise with the hint, script = %q", st.input)
		}
	})

	t.Run("managed role failure with warn falls back with a warning", func(t *testing.T) {
		st := &privStub{dynStubExec: dynStubExec{out: "a\n1\n"}}
		res, err := Target{Exec: st, Dialect: DialectPostgres, Limits: lim}.Run(ctx, stmt, false)
		if err != nil || len(res.Rows) != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "explorer role") {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		if len(st.cmd) != 6 || st.cmd[4] != postgresEnsureExplorerRole || !strings.Contains(st.cmd[2], `U="$POSTGRES_USER"`) || !strings.Contains(st.cmd[2], "U="+ExplorerRole) {
			t.Errorf("warn mode must try the explorer role and fall back, cmd = %q", st.cmd)
		}
	})

	t.Run("managed role failure with refuse fails closed", func(t *testing.T) {
		st := &dynStubExec{out: "a\n1\n"}
		if _, err := (Target{Exec: st, Dialect: DialectPostgres, Limits: lim, SuperuserReads: SuperuserReadsRefuse}).Run(ctx, stmt, false); err != nil {
			t.Fatal(err)
		}
		if len(st.cmd) != 5 || !strings.Contains(st.cmd[2], "exit 1") || strings.Contains(st.cmd[2], `U="$POSTGRES_USER"`) {
			t.Errorf("refuse mode must exit when the role cannot be prepared, cmd = %q", st.cmd)
		}
	})
}
