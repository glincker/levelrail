package dbadvisor

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
)

// restrictedLogin answers like Postgres does for a login without pg_read_all_settings and pg_read_all_stats.
type restrictedLogin struct{ statements, statementsErr string }

type failedExec struct{ err error }

func (f failedExec) Read([]byte) (int, error) { return 0, f.err }
func (failedExec) Close() error               { return nil }

func (l restrictedLogin) ExecWithInput(_ context.Context, _ string, _ []string, stdin io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(stdin)
	sql, out := string(b), "[]"
	refuse := func(msg string) (io.ReadCloser, error) {
		return failedExec{&docker.ExecExitError{ExitCode: 3, Stderr: "ERROR:  " + msg}}, nil
	}
	switch {
	case strings.Contains(sql, "current_setting('shared_preload_libraries')"):
		return refuse(`permission denied to examine "shared_preload_libraries"`)
	case strings.Contains(sql, "pg_extension"):
		out = `{"installed":true,"preload_known":false,"preloaded":false}`
	case strings.Contains(sql, "FROM pg_stat_statements"):
		if l.statementsErr != "" {
			return refuse(l.statementsErr)
		}
		out = l.statements
	}
	return io.NopCloser(strings.NewReader("json\n\"" + strings.ReplaceAll(out, `"`, `""`) + "\"\n")), nil
}

func TestRun_StatementsWithRestrictedLogin(t *testing.T) {
	for _, tc := range []struct {
		name  string
		login restrictedLogin
		want  []string
	}{
		{"hidden rows are counted once", restrictedLogin{statements: `[{"queryid":"7","mean_exec_time":450,"query":"SELECT 1"},` +
			`{"queryid":null,"mean_exec_time":900,"query":"<insufficient privilege>"},{"queryid":null,"mean_exec_time":500,"query":"<insufficient privilege>"}]`},
			[]string{KindSlowStatement, KindStatementsHidden}},
		{"library not loaded", restrictedLogin{statementsErr: `pg_stat_statements must be loaded via "shared_preload_libraries"`}, []string{KindStatementsOff}},
		{"other errors still show", restrictedLogin{statementsErr: "permission denied for view pg_stat_statements"}, []string{KindCheckFailed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := dbviewer.Target{Exec: tc.login, ContainerID: "c1", Dialect: dbviewer.DialectPostgres,
				Limits: dbviewer.Limits{MaxRows: 10, MaxBytes: 1 << 16, MaxCellBytes: 1 << 16, Timeout: time.Second}}
			rep, err := Run(context.Background(), target, testThresholds(), time.Now())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range rep.Findings {
				got = append(got, f.Kind)
				if f.Kind == KindStatementsHidden && f.Evidence["hidden_statements"] != 2 {
					t.Errorf("hidden evidence = %v, want 2 statements", f.Evidence)
				}
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("finding kinds = %v, want %v (%+v)", got, tc.want, rep.Findings)
			}
		})
	}
}
