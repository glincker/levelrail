package dbviewer

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func TestSuperuserSQLNamesPgCatalog(t *testing.T) {
	bare := regexp.MustCompile(`(^|[^.\w])(format|set_config|pg_has_role|has_\w+_privilege)\(|(FROM|JOIN) pg_\w+`)
	for name, sql := range map[string]string{"ensure role": postgresEnsureExplorerRole, "privileged login": privilegedLoginSQL} {
		if m := bare.FindString(strings.ReplaceAll(sql, "pg_catalog.", ".")); m != "" {
			t.Errorf("%s: %q can be shadowed by an object in the database", name, m)
		}
	}
	pin := strings.Index(postgresEnsureExplorerRole, "set_config('search_path', 'pg_catalog, pg_temp', true)")
	if pin < 0 || pin > strings.Index(postgresEnsureExplorerRole, "CREATE ROLE") {
		t.Error("the search path must be pinned before anything else runs, or operators can be shadowed")
	}
}

func TestPostgresLogStaysQuiet(t *testing.T) {
	settings := []string{"log_min_messages=panic", "log_min_error_statement=panic", "log_min_duration_statement=-1", "log_statement=none", "log_error_verbosity=terse"}
	lim := Limits{Timeout: time.Second, MaxRows: 10, MaxBytes: 1 << 20, MaxCellBytes: 1 << 10}
	fallback := postgresCmd(lim, false, false, "mark")[2]
	for _, s := range settings {
		name, value, _ := strings.Cut(s, "=")
		if !strings.Contains(postgresEnsureExplorerRole, "'"+s+"'") || !regexp.MustCompile("SET "+name+" = '?"+value+"'?;").MatchString(postgresEnsureExplorerRole) {
			t.Errorf("the explorer role does not carry %s", s)
		}
		if !strings.Contains(fallback, "-c "+s) {
			t.Errorf("the superuser fallback does not carry %s", s)
		}
	}
	for _, external := range []bool{false, true} {
		f := &editExec{outs: []string{""}}
		tg := editTarget(DialectPostgres, f)
		tg.External = external
		if _, err := tg.Run(context.Background(), Statement{SQL: "update t set a = 'x'", Kind: KindWrite}, true); err != nil {
			t.Fatal(err)
		}
		// An external login may lack the right, and the failed SET would refuse every write.
		if strings.HasPrefix(f.scripts[0], postgresQuietLog) == external {
			t.Errorf("external %v: script = %s", external, f.scripts[0])
		}
	}
}

func TestRunWrite_BoundsMySQLLockWaits(t *testing.T) {
	for _, d := range []Dialect{DialectMySQL, DialectMariaDB} {
		f := &editExec{outs: []string{"", ""}}
		tg := editTarget(d, f)
		tg.Limits.Timeout = 7 * time.Second
		if _, err := tg.Run(context.Background(), Statement{SQL: "delete from t", Kind: KindWrite}, true); err != nil {
			t.Fatal(err)
		}
		before, _, _ := strings.Cut(f.scripts[0], "START TRANSACTION;")
		if !strings.Contains(before, "SET SESSION innodb_lock_wait_timeout=7;\nSET SESSION lock_wait_timeout=7;\n") {
			t.Errorf("%s: lock waits are not bounded: %s", d, f.scripts[0])
		}
	}
}

func TestRunWrite_Outcome(t *testing.T) {
	var refused *QueryError
	cases := []struct {
		name    string
		d       Dialect
		exit    int
		stderr  string
		unknown bool
	}{
		{"psql refusal", DialectPostgres, 3, "psql:<stdin>:9: ERROR:  duplicate key\n", false},
		{"psql cannot connect", DialectPostgres, 2, "psql: error: connection to server at \"h\", port 5432 failed: server closed the connection unexpectedly\n", false},
		{"psql missing", DialectPostgres, 127, "sh: psql: not found\n", false},
		{"psql lost its server", DialectPostgres, 2, "psql:<stdin>:9: server closed the connection unexpectedly\n", true},
		{"psql killed", DialectPostgres, 137, "", true},
		{"mysql refusal", DialectMySQL, 1, "ERROR 1062 (23000) at line 5: Duplicate entry\n", false},
		{"mysql cannot connect", DialectMySQL, 1, "ERROR 2003 (HY000): Can't connect to MySQL server on 'h:3306'\n", false},
		{"mysql lost its server", DialectMySQL, 1, "ERROR 2013 (HY000) at line 5: Lost connection to MySQL server during query\n", true},
		{"mysql killed", DialectMySQL, 137, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tg := editTarget(tc.d, &editExec{outs: []string{""}, fail: &docker.ExecExitError{ExitCode: tc.exit, Stderr: tc.stderr}})
			_, err := tg.Run(context.Background(), Statement{SQL: "delete from t", Kind: KindWrite}, true)
			if errors.Is(err, ErrOutcomeUnknown) != tc.unknown || errors.As(err, &refused) == tc.unknown {
				t.Errorf("err = %v, want unknown outcome %v", err, tc.unknown)
			}
		})
	}
}

func TestRunWrite_CancelAndTimeout(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	st := Statement{SQL: "delete from t", Kind: KindWrite}
	tg := Target{Exec: ctxExec{}, Dialect: DialectPostgres, Limits: Limits{Timeout: time.Second, MaxRows: 1, MaxBytes: 1024, MaxCellBytes: 64}}
	if _, err := tg.Run(gone, st, true); err != nil {
		t.Errorf("a caller that left stopped the write: %v", err)
	}
	if _, err := tg.Run(gone, Statement{SQL: "select 1", Kind: KindQuery}, false); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want a read to stop with its caller", err)
	}
	tg.Exec, tg.Limits.Timeout = ctxExec{block: true}, time.Millisecond-timeoutMargin
	if _, err := tg.Run(context.Background(), st, true); !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, ErrTimeout) {
		t.Errorf("err = %v, want outcome unknown after a timeout", err)
	}
}

// A result cut at the row limit still has to be read to the end, where the commit's failure shows.
func TestRunWrite_TruncatedResultStillReportsFailure(t *testing.T) {
	out := "id\n1\n2\n3\n"
	for _, fail := range []error{nil, io.ErrUnexpectedEOF} {
		tg := editTarget(DialectPostgres, &editExec{outs: []string{out}, fail: fail})
		tg.Limits.MaxRows = 1
		res, err := tg.Run(context.Background(), Statement{SQL: "delete from t returning id", Kind: KindWrite}, true)
		if errors.Is(err, ErrOutcomeUnknown) != (fail != nil) || (fail == nil && (!res.Truncated || len(res.Rows) != 1)) {
			t.Errorf("fail %v: res = %+v, err = %v", fail, res, err)
		}
	}
}

type silentExec struct{ r *io.PipeReader }

func (s silentExec) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return s.r, nil
}

// A local exec stream ignores its context, so Run itself has to let go of a silent statement.
func TestRunEndsWithItsContext(t *testing.T) {
	r, w := io.Pipe()
	defer func() { _ = w.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() {
		tg := Target{Exec: silentExec{r}, Dialect: DialectPostgres, Limits: Limits{Timeout: time.Hour, MaxRows: 1, MaxBytes: 1 << 10, MaxCellBytes: 1 << 10}}
		_, err := tg.Run(ctx, Statement{SQL: "select 1", Kind: KindQuery}, false)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a cut off read reported success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return when its context ended")
	}
}
