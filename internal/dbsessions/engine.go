package dbsessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
)

// timeoutMargin lets the database's own statement timeout fire first.
const timeoutMargin = 5 * time.Second

// rowBytes bounds the output of one session row, so a hostile client name cannot grow memory without limit.
const rowBytes = 32 << 10

// Supported reports whether the dialect has a session view.
func Supported(d dbviewer.Dialect) bool {
	// ref: 17a4cc956c63
	return d == dbviewer.DialectPostgres || d == dbviewer.DialectMySQL || d == dbviewer.DialectMariaDB
}

// List reads the live sessions of t.
func List(ctx context.Context, t dbviewer.Target, o Options) (Snapshot, error) {
	var (
		snap Snapshot
		err  error
	)
	switch {
	case t.Dialect == dbviewer.DialectPostgres:
		snap, err = listPostgres(ctx, t, o)
	case Supported(t.Dialect):
		snap, err = listMySQL(ctx, t, o)
	default:
		return Snapshot{}, ErrUnsupported
	}
	if err != nil {
		return Snapshot{}, err
	}
	finish(&snap, t.Dialect, o)
	return snap, nil
}

// Check says why the named session may not be acted on, or nil. The session it returns for a cancel carries
// the statement id that was shown, so the tolerance is not added up between two readings.
func (s Snapshot) Check(action string, ref Ref) (Session, error) {
	for _, x := range s.Sessions {
		if x.ID != ref.ID || !sameStart(x.Started, ref.Started) {
			continue
		}
		switch {
		case x.Protected != "":
			return x, fmt.Errorf("%w: it is a %s session", ErrProtected, x.Protected)
		case x.RollingBack:
			return x, ErrRollingBack
		case !x.CanAct:
			return x, ErrNoGrant
		case action == ActionCancel && (ref.Statement == "" || !sameStatement(x.StatementID, ref.Statement)):
			return x, ErrStatementChanged
		}
		if action == ActionCancel {
			x.StatementID = ref.Statement
		}
		return x, nil
	}
	return Session{}, ErrGone
}

// Find reads the named session and says why the action may not run on it, or nil.
func Find(ctx context.Context, t dbviewer.Target, o Options, action string, ref Ref) (Session, error) {
	if action != ActionCancel && action != ActionEnd {
		return Session{}, fmt.Errorf("dbsessions: unknown action %q", action)
	}
	o.first = []int64{ref.ID}
	snap, err := List(ctx, t, o)
	if err != nil {
		return Session{}, err
	}
	return snap.Check(action, ref)
}

// Act cancels the statement or ends the connection. The server checks id, start time, protection and, for
// a cancel, the statement again in the same query that acts, so a session that changed since Find is left alone.
func Act(ctx context.Context, t dbviewer.Target, o Options, action string, ref Ref) (Session, error) {
	sess, err := Find(ctx, t, o, action, ref)
	if err != nil {
		return sess, err
	}
	// A caller that leaves must not cut the action off half way: it still has to be audited.
	ctx = context.WithoutCancel(ctx)
	if t.Dialect == dbviewer.DialectPostgres {
		return sess, actPostgres(ctx, t, o, action, sess)
	}
	return sess, actMySQL(ctx, t, o, action, sess)
}

// finish fills the derived fields and applies the statement text rules.
func finish(snap *Snapshot, d dbviewer.Dialect, o Options) {
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		s.Statement = clean(s.Statement, d, o.StatementChars)
		s.App = dbadvisor.CleanName(s.App)
		s.LinkedApp = o.AppIPs[s.Client]
		if s.BlockedBy == nil {
			s.BlockedBy = []int64{}
		}
		s.CanAct = s.Protected == "" && !s.RollingBack && (snap.Access.CanSignal || (s.User != "" && s.User == snap.login))
	}
	if snap.Sessions == nil {
		snap.Sessions = []Session{}
	}
	if snap.Access.Missing == nil {
		snap.Access.Missing = []string{}
	}
	if snap.Access.BlindSpots == nil {
		snap.Access.BlindSpots = []BlindSpot{}
	}
}

func clean(statement string, d dbviewer.Dialect, limit int) string {
	if limit <= 0 || statement == "" {
		return ""
	}
	out := []rune(dbadvisor.CleanSQL(statement, d))
	if len(out) > limit {
		return string(out[:limit]) + "..."
	}
	return string(out)
}

// run executes a fixed script; only parsed or database-provided values reach it. A script that failed
// half way returns the lines it had printed along with the error.
func run(ctx context.Context, t dbviewer.Target, o Options, cmd []string, script string) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout+timeoutMargin)
	defer cancel()
	rc, err := t.Exec.ExecWithInput(ctx, t.ContainerID, cmd, strings.NewReader(script))
	if err != nil {
		return nil, execError(ctx, t.Dialect, err)
	}
	defer func() { _ = rc.Close() }()
	// A local exec stream does not end with ctx.
	defer context.AfterFunc(ctx, func() { _ = rc.Close() })()
	out, readErr := io.ReadAll(io.LimitReader(rc, int64(o.MaxSessions+1)*rowBytes))
	var lines [][]byte
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, []byte(line))
		}
	}
	if readErr != nil {
		return lines, execError(ctx, t.Dialect, readErr)
	}
	return lines, nil
}

// exhaustedMarks are the refusals of a server that has no connection left.
var exhaustedMarks = []string{"too many clients", "remaining connection slots", "too many connections", "error 1040"}

// mysqlErrorRe matches the prefix of a MySQL client error, which carries no data.
var mysqlErrorRe = regexp.MustCompile(`ERROR (\d+) \([0-9A-Z]+\)[^:]*:`)

func execError(ctx context.Context, d dbviewer.Dialect, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("dbsessions: %w", dbviewer.ErrTimeout)
	}
	var exit *docker.ExecExitError
	if errors.As(err, &exit) {
		for _, line := range strings.Split(exit.Stderr, "\n") {
			for _, mark := range exhaustedMarks {
				if strings.Contains(strings.ToLower(line), mark) {
					return ErrConnectionsExhausted
				}
			}
			if m := mysqlErrorRe.FindStringSubmatchIndex(line); m != nil {
				return &EngineError{Code: line[m[2]:m[3]], Message: line[m[0]:m[1]] + " " + dbadvisor.CleanSQL(line[m[1]:], d)}
			}
			if strings.Contains(line, "ERROR") || strings.Contains(line, "FATAL") || strings.HasPrefix(line, "psql:") {
				return &EngineError{Message: dbadvisor.CleanSQL(line, d)}
			}
		}
	}
	return fmt.Errorf("dbsessions: exec: %w", err)
}

// outcome reads the action script's verdict; no matching row means the session or its statement changed.
func outcome(action string, lines [][]byte) error {
	switch {
	case len(lines) > 0 && string(lines[len(lines)-1]) == "done":
		return nil
	case action == ActionCancel:
		return ErrStatementChanged
	}
	return ErrGone
}

// sameStart compares two start tokens; MySQL's is the server's boot second, which can read one off.
func sameStart(have, want string) bool {
	a, errA := strconv.ParseInt(have, 10, 64)
	b, errB := strconv.ParseInt(want, 10, 64)
	if errA == nil && errB == nil {
		return a-b >= -bootSkewSeconds && a-b <= bootSkewSeconds
	}
	return have == want
}

// sameStatement compares two statement ids. MySQL's starts with a second, which can read a little off.
func sameStatement(have, want string) bool {
	haveAt, haveText, _ := strings.Cut(have, ".")
	wantAt, wantText, _ := strings.Cut(want, ".")
	return haveText == wantText && sameStart(haveAt, wantAt)
}

func idList(ids []int64) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(out, ",")
}

func decodeLine[T any](line []byte) (T, error) {
	var v T
	if err := json.Unmarshal(line, &v); err != nil {
		return v, fmt.Errorf("dbsessions: read the database's answer: %w", err)
	}
	return v, nil
}
