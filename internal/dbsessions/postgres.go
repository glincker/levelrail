package dbsessions

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// pgProtected is the one definition of a session that is never acted on, shared by the list and the action.
// psql from the server's own address is Levelrail's console, restore or migration.
var pgProtected = `CASE
  WHEN a.backend_type IN ('walsender', 'walreceiver', 'logical replication worker', 'logical replication launcher') THEN 'replication'
  WHEN coalesce(a.backend_type, 'client backend') <> 'client backend' THEN 'maintenance'
  WHEN a.application_name IN ('pg_dump', 'pg_dumpall', 'pg_restore', 'pg_basebackup') THEN 'backup'
  WHEN left(a.application_name, ` + tableRestorePrefixLen + `) = '` + TableRestorePrefix + `' THEN 'backup'
  WHEN a.usename = '` + dbviewer.ExplorerRole + `' OR a.application_name LIKE 'levelrail%' THEN 'levelrail'
  WHEN a.application_name = 'psql' AND a.client_addr IS NOT DISTINCT FROM inet_client_addr() THEN 'levelrail'
  WHEN a.state = 'active' AND a.query ~* '^\s*(vacuum|analyze|reindex|cluster)\M' THEN 'maintenance'
  ELSE '' END`

var tableRestorePrefixLen = strconv.Itoa(len(TableRestorePrefix))

const pgMeta = `SELECT json_build_object(
  'max', current_setting('max_connections')::int,
  'reserved', current_setting('superuser_reserved_connections')::int,
  'used', (SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE coalesce(backend_type, 'client backend') = 'client backend' AND datname IS NOT NULL),
  'login', current_user,
  'sees_all', pg_catalog.pg_has_role(current_user, 'pg_read_all_stats', 'USAGE'),
  'can_signal', pg_catalog.pg_has_role(current_user, 'pg_signal_backend', 'USAGE'));
`

// pgSessions keeps the asked for sessions and then blockers first, so a cut list never loses them.
var pgSessions = `WITH s AS (
  SELECT a.pid, a.backend_start AS started, a.usename AS "user", a.datname AS database, host(a.client_addr) AS client,
    a.application_name AS app, coalesce(a.backend_type, 'client backend') AS backend, a.state, a.wait_event_type AS wait_type, a.wait_event AS wait,
    greatest(0, extract(epoch FROM now() - a.xact_start))::bigint AS xact_sec,
    greatest(0, extract(epoch FROM now() - CASE WHEN a.state = 'active' THEN a.query_start ELSE a.state_change END))::bigint AS state_sec,
    left(a.query, 4000) AS query, a.query_start, pg_catalog.pg_blocking_pids(a.pid) AS blocked_by, ` + pgProtected + ` AS protected
  FROM pg_catalog.pg_stat_activity a WHERE a.pid <> pg_catalog.pg_backend_pid()
), b AS (SELECT DISTINCT unnest(blocked_by) AS pid FROM s)
SELECT row_to_json(s) FROM s WHERE s.backend = 'client backend' OR s.pid IN (SELECT pid FROM b)
ORDER BY (s.pid = ANY (:'first'::bigint[])) DESC, (s.pid IN (SELECT pid FROM b)) DESC, cardinality(s.blocked_by) DESC, s.xact_sec DESC NULLS LAST
LIMIT :'max_rows'::int;
`

type pgRow struct {
	PID       int64   `json:"pid"`
	Started   string  `json:"started"`
	User      string  `json:"user"`
	Database  string  `json:"database"`
	Client    string  `json:"client"`
	App       string  `json:"app"`
	State     string  `json:"state"`
	WaitType  string  `json:"wait_type"`
	Wait      string  `json:"wait"`
	XactSec   int64   `json:"xact_sec"`
	StateSec  int64   `json:"state_sec"`
	Query     string  `json:"query"`
	QueryAt   string  `json:"query_start"`
	BlockedBy []int64 `json:"blocked_by"`
	Protected string  `json:"protected"`
}

type metaRow struct {
	Max       int     `json:"max"`
	Reserved  int     `json:"reserved"`
	Used      int     `json:"used"`
	Login     string  `json:"login"`
	Host      string  `json:"host"`
	SeesAll   sqlBool `json:"sees_all"`
	CanSignal sqlBool `json:"can_signal"`
}

// sqlBool reads a boolean that Postgres sends as true and MySQL as 1.
type sqlBool bool

func (b *sqlBool) UnmarshalJSON(data []byte) error {
	// ref: 5de787b5686d
	switch string(data) {
	case "true", "1":
		*b = true
	case "false", "0", "null":
		*b = false
	default:
		return fmt.Errorf("dbsessions: not a boolean: %s", data)
	}
	return nil
}

// pgCommand runs psql as the admin login. Apps can use the same login, so the slots Postgres reserves for
// superusers may be taken as well.
// Values arrive as positional arguments and psql quotes them, so they are never part of the SQL text.
func pgCommand(t dbviewer.Target, o Options, vars string, args ...string) []string {
	env := fmt.Sprintf(`PGAPPNAME=levelrail-sessions PGCONNECT_TIMEOUT=10 PGOPTIONS="-c statement_timeout=%d" `, o.Timeout.Milliseconds())
	login := ` -U "$POSTGRES_USER" "$POSTGRES_USER"`
	if t.External {
		login = ""
	}
	cmd := []string{"sh", "-c", env + `exec psql -X -q -At --no-password -v ON_ERROR_STOP=1 ` + vars + login, "sh"}
	return append(cmd, args...)
}

func listPostgres(ctx context.Context, t dbviewer.Target, o Options) (Snapshot, error) {
	lines, err := run(ctx, t, o, pgCommand(t, o, `-v max_rows="$1" -v first="$2"`, strconv.Itoa(o.MaxSessions+1), "{"+idList(o.first)+"}"), pgMeta+pgSessions)
	if err != nil {
		return Snapshot{}, err
	}
	if len(lines) == 0 {
		return Snapshot{}, &EngineError{Message: "the database returned nothing"}
	}
	return parsePostgres(lines, o.MaxSessions)
}

func parsePostgres(lines [][]byte, maxSessions int) (Snapshot, error) {
	meta, err := decodeLine[metaRow](lines[0])
	if err != nil {
		return Snapshot{}, err
	}
	snap := metaSnapshot(meta)
	snap.Access.BlockingVisible = true
	if !snap.Access.SeesAll {
		snap.Access.Missing = append(snap.Access.Missing, "GRANT pg_read_all_stats")
	}
	if !snap.Access.CanSignal {
		snap.Access.Missing = append(snap.Access.Missing, "GRANT pg_signal_backend")
	}
	for _, line := range lines[1:] {
		r, err := decodeLine[pgRow](line)
		if err != nil {
			return Snapshot{}, err
		}
		if len(snap.Sessions) == maxSessions {
			snap.Truncated = true
			break
		}
		// The last statement of an idle session is over, so there is nothing to cancel.
		statement := ""
		if r.State == "active" {
			statement = r.QueryAt
		}
		snap.Sessions = append(snap.Sessions, Session{
			ID: r.PID, Started: r.Started, User: r.User, Database: r.Database, Client: r.Client, App: r.App,
			State: r.State, WaitType: r.WaitType, Wait: r.Wait, TransactionSeconds: r.XactSec, StateSeconds: r.StateSec,
			Statement: r.Query, StatementID: statement, BlockedBy: r.BlockedBy, Protected: r.Protected,
		})
	}
	return snap, nil
}

func metaSnapshot(m metaRow) Snapshot {
	return Snapshot{
		MaxConnections: m.Max, UsedConnections: m.Used, ReservedConnections: m.Reserved, login: m.Login, host: clientHost(m.Host),
		Access: Access{SeesAll: bool(m.SeesAll), CanSignal: bool(m.CanSignal)},
	}
}

func actPostgres(ctx context.Context, t dbviewer.Target, o Options, action string, sess Session) error {
	fn, vars, match := "pg_terminate_backend", `-v pid="$1" -v started="$2"`, ""
	args := []string{strconv.FormatInt(sess.ID, 10), sess.Started}
	if action == ActionCancel {
		fn, vars, match = "pg_cancel_backend", vars+` -v statement="$3"`, "\n  AND a.state = 'active' AND a.query_start = :'statement'::timestamptz"
		args = append(args, sess.StatementID)
	}
	for _, at := range args[1:] {
		if _, err := time.Parse(time.RFC3339Nano, at); err != nil {
			return ErrGone
		}
	}
	script := `SELECT CASE WHEN pg_catalog.` + fn + `(a.pid) THEN 'done' ELSE 'refused' END
FROM pg_catalog.pg_stat_activity a
WHERE a.pid = :'pid'::int AND a.backend_start = :'started'::timestamptz AND a.pid <> pg_catalog.pg_backend_pid()` + match + `
  AND (` + pgProtected + `) = '';
`
	lines, err := run(ctx, t, o, pgCommand(t, o, vars, args...), script)
	if err != nil {
		return err
	}
	return outcome(action, lines)
}
