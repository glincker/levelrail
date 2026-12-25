package dbsessions

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
)

type fakeExec struct {
	outputs []string
	// errs fails the call of the same number after its output was read.
	errs    map[int]error
	cmds    [][]string
	scripts []string
}

func (f *fakeExec) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	in, _ := io.ReadAll(stdin)
	f.cmds, f.scripts = append(f.cmds, cmd), append(f.scripts, string(in))
	out := ""
	if len(f.outputs) > 0 {
		out, f.outputs = f.outputs[0], f.outputs[1:]
	}
	return io.NopCloser(io.MultiReader(strings.NewReader(out), endWith{f.errs[len(f.cmds)-1]})), nil
}

// endWith ends a stream with an error, the way a failed command does, or with a plain end.
type endWith struct{ err error }

func (e endWith) Read([]byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	return 0, io.EOF
}

func refusal(stderr string) error { return &docker.ExecExitError{ExitCode: 1, Stderr: stderr} }

const (
	testStart = "2026-12-24T10:00:00.5+00:00"
	testMeta  = `{"max":100,"reserved":3,"used":90,"login":"app","sees_all":true,"can_signal":true}` + "\n"
	testRows  = `{"pid":10,"started":"2026-12-24T10:00:00.5+00:00","user":"app","client":"10.0.0.2","app":"web","state":"idle in transaction","xact_sec":900,"query":"UPDATE t SET token = 'hunter2secret'","query_start":"2026-12-24T10:04:30+00:00","blocked_by":[],"protected":""}
{"pid":11,"started":"2026-12-24T10:01:00+00:00","user":"app","state":"active","query":"SELECT 1","query_start":"2026-12-24T10:05:00+00:00","blocked_by":[10],"protected":""}
{"pid":12,"started":"2026-12-24T10:02:00+00:00","user":"app","app":"pg_dump","state":"active","blocked_by":[11],"protected":"backup"}
`
)

func testTarget(f *fakeExec) dbviewer.Target {
	return dbviewer.Target{Exec: f, ContainerID: "c", Dialect: dbviewer.DialectPostgres}
}

func testOptions() Options {
	return Options{Timeout: time.Second, MaxSessions: 100, StatementChars: 200, AppIPs: map[string]string{"10.0.0.2": "shop"}}
}

func TestListMasksStatementsAndLinksApps(t *testing.T) {
	snap, err := List(context.Background(), testTarget(&fakeExec{outputs: []string{testMeta + testRows}}), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	root := snap.Sessions[0]
	if strings.Contains(root.Statement, "hunter2secret") || root.LinkedApp != "shop" || !root.CanAct || snap.Sessions[2].CanAct {
		t.Fatalf("sessions = %+v", snap.Sessions)
	}
	o := testOptions()
	o.StatementChars = 0
	snap, err = List(context.Background(), testTarget(&fakeExec{outputs: []string{testMeta + testRows}}), o)
	if err != nil || snap.Sessions[0].Statement != "" {
		t.Fatalf("statement not withheld: %q %v", snap.Sessions[0].Statement, err)
	}
}

func TestDiagnoseNamesRootBlocker(t *testing.T) {
	snap, err := List(context.Background(), testTarget(&fakeExec{outputs: []string{testMeta + testRows}}), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	d := Diagnose(snap, Thresholds{IdleTransaction: time.Minute, ConnectionPercent: 80})
	if d.Status != StatusBlocked || d.Root == nil || d.Root.ID != 10 || d.Waiting != 2 || !d.ConnectionsHigh {
		t.Fatalf("diagnosis = %+v", d)
	}
}

func TestTreeEndsOnCycleAndShowsUnknownBlocker(t *testing.T) {
	roots := Tree([]Session{{ID: 1, BlockedBy: []int64{2}}, {ID: 2, BlockedBy: []int64{1}}, {ID: 3, BlockedBy: []int64{0}}})
	if len(roots) != 2 {
		t.Fatalf("roots = %+v", roots)
	}
	unknown := false
	for _, r := range roots {
		unknown = unknown || (r.ID == 0 && r.Unknown)
		if waiting(r) != 1 {
			t.Fatalf("node = %+v", r)
		}
	}
	if !unknown {
		t.Fatalf("roots = %+v", roots)
	}
}

func TestActRefusesReusedAndProtectedSessions(t *testing.T) {
	cases := []struct {
		name    string
		pid     int64
		started string
		want    error
	}{
		{"reused id", 10, "2026-12-24T09:00:00+00:00", ErrGone},
		{"backup", 12, "2026-12-24T10:02:00+00:00", ErrProtected},
		{"missing", 99, testStart, ErrGone},
	}
	for _, tc := range cases {
		f := &fakeExec{outputs: []string{testMeta + testRows}}
		_, err := Act(context.Background(), testTarget(f), testOptions(), ActionEnd, Ref{ID: tc.pid, Started: tc.started})
		if !errors.Is(err, tc.want) || len(f.scripts) != 1 {
			t.Errorf("%s: err = %v, execs = %d", tc.name, err, len(f.scripts))
		}
	}
}

func TestActPassesValuesAsArgumentsAndChecksStart(t *testing.T) {
	f := &fakeExec{outputs: []string{testMeta + testRows, "done\n"}}
	if _, err := Act(context.Background(), testTarget(f), testOptions(), ActionEnd, Ref{ID: 10, Started: testStart}); err != nil {
		t.Fatal(err)
	}
	script, cmd := f.scripts[1], f.cmds[1]
	if strings.Contains(script, testStart) || !strings.Contains(script, "backend_start = :'started'") || !strings.Contains(script, "pg_terminate_backend") {
		t.Fatalf("script = %s", script)
	}
	if cmd[len(cmd)-2] != "10" || cmd[len(cmd)-1] != testStart {
		t.Fatalf("cmd = %v", cmd)
	}
	f = &fakeExec{outputs: []string{testMeta + testRows, ""}}
	if _, err := Act(context.Background(), testTarget(f), testOptions(), ActionEnd, Ref{ID: 10, Started: testStart}); !errors.Is(err, ErrGone) {
		t.Fatalf("changed between read and act: %v", err)
	}
}

func TestCancelIsBoundToTheStatementShown(t *testing.T) {
	const shown, started = "2026-12-24T10:05:00+00:00", "2026-12-24T10:01:00+00:00"
	for _, statement := range []string{"", "2026-12-24T10:04:00+00:00"} {
		f := &fakeExec{outputs: []string{testMeta + testRows}}
		_, err := Act(context.Background(), testTarget(f), testOptions(), ActionCancel, Ref{ID: 11, Started: started, Statement: statement})
		if !errors.Is(err, ErrStatementChanged) || len(f.scripts) != 1 {
			t.Errorf("statement %q: err = %v, execs = %d", statement, err, len(f.scripts))
		}
	}
	idle := Ref{ID: 10, Started: testStart, Statement: "2026-12-24T10:04:30+00:00"}
	if _, err := Act(context.Background(), testTarget(&fakeExec{outputs: []string{testMeta + testRows}}), testOptions(), ActionCancel, idle); !errors.Is(err, ErrStatementChanged) {
		t.Fatalf("cancel of a finished statement: %v", err)
	}
	f := &fakeExec{outputs: []string{testMeta + testRows, "done\n"}}
	ref := Ref{ID: 11, Started: started, Statement: shown}
	if _, err := Act(context.Background(), testTarget(f), testOptions(), ActionCancel, ref); err != nil {
		t.Fatal(err)
	}
	if cmd := f.cmds[1]; !strings.Contains(f.scripts[1], "a.state = 'active' AND a.query_start = :'statement'::timestamptz") || cmd[len(cmd)-1] != shown {
		t.Fatalf("script = %s cmd = %v", f.scripts[1], cmd)
	}
	f = &fakeExec{outputs: []string{testMeta + testRows, ""}}
	if _, err := Act(context.Background(), testTarget(f), testOptions(), ActionCancel, ref); !errors.Is(err, ErrStatementChanged) {
		t.Fatalf("statement changed between read and act: %v", err)
	}
}

func TestLoginWithoutSignalGrantOnlyActsOnItsOwn(t *testing.T) {
	meta := `{"max":100,"used":1,"login":"reader","sees_all":false,"can_signal":false}` + "\n"
	f := &fakeExec{outputs: []string{meta + testRows}}
	if _, err := Act(context.Background(), testTarget(f), testOptions(), ActionEnd, Ref{ID: 10, Started: testStart}); !errors.Is(err, ErrNoGrant) {
		t.Fatalf("err = %v", err)
	}
}

const (
	myMeta = `{"max":151,"used":2,"login":"root","host":"localhost","sees_all":1,"can_signal":1}` + "\n"
	myRow  = `{"pid":7,"boot":1000,"user":"app","client":"10.0.0.2:5000","command":"Sleep","xact_sec":400,"protected":""}` + "\n"
	myOn   = `{"on":1}` + "\n"
)

func mysqlTarget(f *fakeExec, d dbviewer.Dialect) dbviewer.Target {
	target := testTarget(f)
	target.Dialect = d
	return target
}

func TestMySQLActChecksBootSecondAndProtection(t *testing.T) {
	f := &fakeExec{outputs: []string{myMeta + myRow, myOn, myOn, "done\n"}}
	sess, err := Act(context.Background(), mysqlTarget(f, dbviewer.DialectMySQL), testOptions(), ActionEnd, Ref{ID: 7, Started: "1001"})
	if err != nil || sess.State != "idle in transaction" || sess.Client != "10.0.0.2" {
		t.Fatalf("sess = %+v err = %v", sess, err)
	}
	if s := f.scripts[3]; !strings.Contains(s, "KILL CONNECTION") || !strings.Contains(s, "p.ID = 7") || !strings.Contains(s, "Binlog Dump") || strings.Contains(s, "SHA2") {
		t.Fatalf("script = %s", s)
	}
}

func TestMySQLCancelComparesTheStatement(t *testing.T) {
	row := func(query, at string) string {
		return `{"pid":7,"boot":1000,"user":"app","client":"10.0.0.2:5000","command":"Query","query":"` + query + `","query_at":` + at + `,"protected":""}` + "\n"
	}
	ctx := context.Background()
	snap, err := List(ctx, mysqlTarget(&fakeExec{outputs: []string{myMeta + row("SELECT 1", "5000"), myOn, myOn}}, dbviewer.DialectMySQL), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	id := snap.Sessions[0].StatementID
	if id == "" || id == snap.Sessions[0].digest {
		t.Fatalf("statement id = %q", id)
	}
	ref := Ref{ID: 7, Started: "1000", Statement: id}
	for _, later := range []string{row("SELECT 2", "5000"), row("SELECT 1", "5003")} {
		f := &fakeExec{outputs: []string{myMeta + later, myOn, myOn}}
		if _, err := Act(ctx, mysqlTarget(f, dbviewer.DialectMySQL), testOptions(), ActionCancel, ref); !errors.Is(err, ErrStatementChanged) || len(f.scripts) != 3 {
			t.Fatalf("%s: err = %v execs = %d", later, err, len(f.scripts))
		}
	}
	// The second may read a little off, but the kill compares with the one that was shown.
	f := &fakeExec{outputs: []string{myMeta + row("SELECT 1", "5002"), myOn, myOn, "done\n"}}
	if _, err := Act(ctx, mysqlTarget(f, dbviewer.DialectMySQL), testOptions(), ActionCancel, ref); err != nil {
		t.Fatal(err)
	}
	if s := f.scripts[3]; !strings.Contains(s, "KILL QUERY") || !strings.Contains(s, "- 5000) <= 2") || !strings.Contains(s, "256) = '"+snap.Sessions[0].digest+"'") {
		t.Fatalf("script = %s", s)
	}
}

func TestDiagnoseUnknownWhenLocksCannotBeRead(t *testing.T) {
	metaWait := `{"pid":7,"boot":1000,"user":"app","client":"10.0.0.2:5000","command":"Query","state":"Waiting for table metadata lock","query":"ALTER TABLE t","protected":""}` + "\n"
	cases := []struct {
		name    string
		dialect dbviewer.Dialect
		row     string
		rowsOut string
		rowsErr error
		metaOut string
		metaErr error
		want    string
		cause   string
	}{
		{"both read", dbviewer.DialectMySQL, myRow, myOn, nil, myOn, nil, StatusIdleTransaction, ""},
		{"no grant", dbviewer.DialectMySQL, myRow, "", refusal("ERROR 1142 (42000) at line 2: SELECT command denied to user 'app'@'h' for table 'data_lock_waits'"), myOn, nil, StatusUnknown, CauseNoGrant},
		{"no such table on 5.7", dbviewer.DialectMySQL, myRow, "", refusal("ERROR 1146 (42S02) at line 5: Table 'performance_schema.data_lock_waits' doesn't exist"), myOn, nil, StatusUnknown, CauseUnsupported},
		{"timeout", dbviewer.DialectMySQL, myRow, myOn, nil, "", refusal("ERROR 3024 (HY000) at line 3: Query execution was interrupted"), StatusUnknown, CauseTimeout},
		{"performance schema off", dbviewer.DialectMySQL, myRow, `{"on":0}` + "\n", nil, `{"on":0}` + "\n", nil, StatusUnknown, CauseDisabled},
		{"other failure", dbviewer.DialectMySQL, myRow, "", errors.New("exec lost"), myOn, nil, StatusUnknown, CauseFailed},
		{"mariadb gap", dbviewer.DialectMariaDB, myRow, myOn, nil, "", nil, StatusIdleTransaction, CauseUnsupported},
		{"mariadb metadata wait", dbviewer.DialectMariaDB, metaWait, myOn, nil, "", nil, StatusUnknown, CauseUnsupported},
	}
	for _, tc := range cases {
		f := &fakeExec{outputs: []string{myMeta + tc.row, tc.rowsOut, tc.metaOut}, errs: map[int]error{1: tc.rowsErr, 2: tc.metaErr}}
		snap, err := List(context.Background(), mysqlTarget(f, tc.dialect), testOptions())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		cause := ""
		if spots := snap.Access.BlindSpots; len(spots) > 0 {
			cause = spots[0].Cause
		}
		d := Diagnose(snap, Thresholds{IdleTransaction: time.Minute, ConnectionPercent: 80})
		if d.Status != tc.want || cause != tc.cause || strings.Contains(d.Summary, "Nothing is blocked") {
			t.Errorf("%s: cause = %q diagnosis = %+v", tc.name, cause, d)
		}
		if tc.dialect == dbviewer.DialectMariaDB && !strings.Contains(d.Summary, "Table metadata lock waits were not read") {
			t.Errorf("%s: gap not named: %q", tc.name, d.Summary)
		}
	}
}

func TestOneFailedLockQueryKeepsTheOther(t *testing.T) {
	waiter := `{"pid":8,"boot":1000,"user":"app","client":"10.0.0.3:5000","command":"Query","query":"ALTER TABLE t","protected":""}` + "\n"
	f := &fakeExec{
		outputs: []string{myMeta + myRow + waiter, "", myOn + `{"waiter":8,"blocker":7}` + "\n"},
		errs:    map[int]error{1: refusal("ERROR 1142 (42000) at line 2: denied")},
	}
	snap, err := List(context.Background(), mysqlTarget(f, dbviewer.DialectMySQL), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	d := Diagnose(snap, Thresholds{ConnectionPercent: 80})
	if d.Status != StatusBlocked || d.Root.ID != 7 || !strings.Contains(d.Summary, "Row lock waits were not read") {
		t.Fatalf("diagnosis = %+v", d)
	}
	for _, script := range f.scripts[1:] {
		if !strings.HasPrefix(script, "SET SESSION MAX_EXECUTION_TIME=1000;") {
			t.Errorf("wait query has no time limit: %s", script)
		}
	}
}

func TestExhaustedConnectionsAreNamed(t *testing.T) {
	for d, stderrs := range map[dbviewer.Dialect][]string{
		dbviewer.DialectPostgres: {
			"psql: error: connection to server on socket failed: FATAL:  sorry, too many clients already",
			"psql: error: FATAL:  remaining connection slots are reserved for roles with the SUPERUSER attribute",
		},
		dbviewer.DialectMySQL:   {"ERROR 1040 (HY000): Too many connections"},
		dbviewer.DialectMariaDB: {"ERROR 1040 (08004): Too many connections"},
	} {
		for _, stderr := range stderrs {
			_, err := List(context.Background(), mysqlTarget(&fakeExec{errs: map[int]error{0: refusal(stderr)}}, d), testOptions())
			if !errors.Is(err, ErrConnectionsExhausted) {
				t.Errorf("%s: %q gave %v", d, stderr, err)
			}
		}
	}
}

func TestEngineErrorKeepsCodeAndHidesValues(t *testing.T) {
	f := &fakeExec{errs: map[int]error{0: refusal("ERROR 1064 (42000) at line 1: syntax near 'topsecret'")}}
	_, err := List(context.Background(), mysqlTarget(f, dbviewer.DialectMySQL), testOptions())
	var ee *EngineError
	if !errors.As(err, &ee) || ee.Code != "1064" || strings.Contains(ee.Message, "topsecret") || !strings.Contains(ee.Message, "ERROR 1064") {
		t.Fatalf("err = %v", err)
	}
}

func TestProtectedRules(t *testing.T) {
	if !strings.Contains(pgProtected, "left(a.application_name, 4) = 'tbr_' THEN 'backup'") {
		t.Errorf("table restores are not protected: %s", pgProtected)
	}
	if !strings.Contains(mysqlProtected(false), "'localhost'") {
		t.Error("a local login in the managed container must be protected")
	}
	if strings.Contains(mysqlProtected(true), "'localhost'") {
		t.Error("an app on the external database's own host must not be protected")
	}
}

func TestMySQLClientProgramsAreProtected(t *testing.T) {
	meta := `{"max":151,"used":4,"login":"app","host":"10.0.0.9:4000","sees_all":1,"can_signal":1}` + "\n"
	row := func(id, client string) string {
		return `{"pid":` + id + `,"boot":1000,"user":"app","client":"` + client + `","command":"Sleep","protected":""}` + "\n"
	}
	programs := `{"client":1,"program":"mysqldump"}` + "\n" + `{"client":2,"program":"mysql"}` + "\n" + `{"client":3,"program":"mysql"}` + "\n"
	f := &fakeExec{
		outputs: []string{meta + row("1", "10.0.0.5:1") + row("2", "10.0.0.9:1") + row("3", "10.0.0.5:2") + row("4", "10.0.0.9:2"), programs, myOn},
		// The names were printed before the wait query failed, so they still count.
		errs: map[int]error{1: refusal("ERROR 1146 (42S02) at line 5: no such table")},
	}
	target := mysqlTarget(f, dbviewer.DialectMySQL)
	target.External = true
	snap, err := List(context.Background(), target, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{ProtectedBackup, ProtectedLevelrail, "", ""} {
		if got := snap.Sessions[i].Protected; got != want {
			t.Errorf("session %d protected = %q, want %q", i+1, got, want)
		}
	}
}

func TestMariaDBProgramNamesAreOptional(t *testing.T) {
	names := `{"client":7,"program":"mariadb-dump"}` + "\n"
	for _, tc := range []struct {
		out  string
		err  error
		want string
	}{
		{names, nil, ProtectedBackup},
		{"", refusal("ERROR 1142 (42000) at line 2: denied"), ""},
	} {
		f := &fakeExec{outputs: []string{myMeta + myRow, myOn, tc.out}, errs: map[int]error{2: tc.err}}
		snap, err := List(context.Background(), mysqlTarget(f, dbviewer.DialectMariaDB), testOptions())
		if err != nil || snap.Sessions[0].Protected != tc.want || !strings.Contains(f.scripts[2], "session_connect_attrs") {
			t.Fatalf("sessions = %+v err = %v", snap.Sessions, err)
		}
		if a := snap.Access; !a.BlockingVisible || len(a.BlindSpots) != 1 || len(a.Missing) != 0 {
			t.Errorf("names that cannot be read changed the lock reading: %+v", a)
		}
	}
}

func TestApplicationNamesStayDistinct(t *testing.T) {
	rows := strings.NewReplacer(`"app":"web"`, `"app":"worker-1"`, `"app":"pg_dump"`, `"app":"worker-2\u0007`+strings.Repeat("x", 1000)+`"`).Replace(testRows)
	snap, err := List(context.Background(), testTarget(&fakeExec{outputs: []string{testMeta + rows}}), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if a, b := snap.Sessions[0].App, snap.Sessions[2].App; a != "worker-1" || !strings.HasPrefix(b, "worker-2x") || len(b) >= 1000 {
		t.Fatalf("names = %q %q", a, b)
	}
}

func TestCutListStillFindsTheSession(t *testing.T) {
	f := &fakeExec{outputs: []string{testMeta + testRows}}
	if _, err := Find(context.Background(), testTarget(f), testOptions(), ActionEnd, Ref{ID: 10, Started: testStart}); err != nil {
		t.Fatal(err)
	}
	if cmd := f.cmds[0]; cmd[len(cmd)-1] != "{10}" || !strings.Contains(f.scripts[0], "ANY (:'first'::bigint[])") {
		t.Fatalf("cmd = %v", cmd)
	}

	o := testOptions()
	o.MaxSessions = 1
	waiter := `{"pid":9,"boot":1000,"user":"app","client":"10.0.0.3:5000","command":"Query","protected":""}` + "\n"
	f = &fakeExec{outputs: []string{myMeta + myRow + waiter, myOn + `{"waiter":9,"blocker":8}` + "\n", myOn, myMeta + waiter}}
	snap, err := List(context.Background(), mysqlTarget(f, dbviewer.DialectMySQL), o)
	if err != nil || !strings.Contains(f.scripts[3], "p.ID IN (0,8,9)") {
		t.Fatalf("a cut list lost its blocker: %v %v", err, f.scripts)
	}
	if len(snap.Sessions) != 1 || len(snap.Sessions[0].BlockedBy) != 1 {
		t.Fatalf("sessions = %+v", snap.Sessions)
	}
}
