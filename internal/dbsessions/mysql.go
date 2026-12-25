package dbsessions

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/mysqlssl"
)

// bootSkewSeconds is the rounding error of "now minus uptime" and of "now minus running time". MySQL has no session start time and never
// reuses a connection id while it runs, so the id plus the server's boot second names one session.
const bootSkewSeconds = 2

// mysqlProtected is shared by the list and the action. A local login is Levelrail's own console, dump or
// restore, or a shell inside the container; on an external server it is anything on that host.
func mysqlProtected(external bool) string {
	// ref: 95a22c456f89
	local := `
  WHEN SUBSTRING_INDEX(p.HOST, ':', 1) IN ('localhost', '127.0.0.1', '') THEN 'levelrail'`
	if external {
		local = ""
	}
	return `CASE
  WHEN p.COMMAND IN ('Binlog Dump', 'Binlog Dump GTID', 'Slave_IO', 'Slave_SQL', 'Slave_worker') OR p.USER = 'system user' THEN 'replication'
  WHEN p.USER = 'event_scheduler' OR p.COMMAND = 'Daemon' THEN 'maintenance'
  WHEN p.INFO LIKE '%SQL_NO_CACHE%' THEN 'backup'
  WHEN p.INFO REGEXP '^[[:space:]]*(OPTIMIZE|ANALYZE|REPAIR|CHECK)[[:space:]]' THEN 'maintenance'` + local + `
  ELSE '' END`
}

const mysqlFrom = `FROM information_schema.PROCESSLIST p
LEFT JOIN information_schema.INNODB_TRX t ON t.trx_mysql_thread_id = p.ID`

// statusSchema is where each engine keeps the Uptime counter.
func statusSchema(d dbviewer.Dialect) string {
	if d == dbviewer.DialectMariaDB {
		return "information_schema"
	}
	return "performance_schema"
}

func mysqlTimeout(d dbviewer.Dialect, o Options) string {
	if d == dbviewer.DialectMariaDB {
		return fmt.Sprintf("SET SESSION max_statement_time=%.3f;\n", o.Timeout.Seconds())
	}
	return fmt.Sprintf("SET SESSION MAX_EXECUTION_TIME=%d;\n", o.Timeout.Milliseconds())
}

func mysqlPreamble(d dbviewer.Dialect, o Options) string {
	return mysqlTimeout(d, o) + "SET @boot := UNIX_TIMESTAMP() - (SELECT CAST(VARIABLE_VALUE AS UNSIGNED) FROM " +
		statusSchema(d) + ".global_status WHERE VARIABLE_NAME = 'Uptime');\n"
}

// mysqlStatement is the text the list reads and a cancel compares, so both must cut it alike.
const mysqlStatement = `LEFT(p.INFO, 4000)`

// mysqlStatementAt is the second the statement started; the text alone would also match a repeated statement.
const mysqlStatementAt = `CAST(UNIX_TIMESTAMP() AS SIGNED) - CAST(p.TIME AS SIGNED)`

const mysqlGrantee = `CONCAT('''', SUBSTRING_INDEX(CURRENT_USER(), '@', 1), '''@''', SUBSTRING_INDEX(CURRENT_USER(), '@', -1), '''')`

const mysqlMeta = `SELECT JSON_OBJECT(
  'max', @@max_connections, 'reserved', 1,
  'used', (SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE USER NOT IN ('system user', 'event_scheduler')),
  'login', SUBSTRING_INDEX(CURRENT_USER(), '@', 1), 'host', (SELECT HOST FROM information_schema.PROCESSLIST WHERE ID = CONNECTION_ID()),
  'sees_all', (SELECT COUNT(*) > 0 FROM information_schema.USER_PRIVILEGES WHERE GRANTEE = ` + mysqlGrantee + ` AND PRIVILEGE_TYPE IN ('PROCESS', 'SUPER')),
  'can_signal', (SELECT COUNT(*) > 0 FROM information_schema.USER_PRIVILEGES WHERE GRANTEE = ` + mysqlGrantee + ` AND PRIVILEGE_TYPE IN ('CONNECTION_ADMIN', 'CONNECTION ADMIN', 'SUPER')));
`

// mysqlSessions keeps the sessions named in first at the top, so a cut list never loses them.
func mysqlSessions(o Options, external bool) string {
	return `SELECT JSON_OBJECT('pid', p.ID, 'boot', CAST(@boot AS SIGNED), 'user', p.USER, 'client', p.HOST, 'database', p.DB, 'command', p.COMMAND,
  'state', p.STATE, 'state_sec', p.TIME, 'query', ` + mysqlStatement + `, 'query_at', ` + mysqlStatementAt + `,
  'xact_sec', GREATEST(0, TIMESTAMPDIFF(SECOND, t.trx_started, NOW())), 'trx_state', t.trx_state, 'protected', ` + mysqlProtected(external) + `)
` + mysqlFrom + `
WHERE p.ID <> CONNECTION_ID()
ORDER BY (p.ID IN (` + idList(append([]int64{0}, o.first...)) + `)) DESC, (t.trx_started IS NULL), t.trx_started, p.TIME DESC LIMIT ` + strconv.Itoa(o.MaxSessions+1) + ";\n"
}

// lockSource is one place an engine publishes who waits for whom. Each is read on its own, so one that
// fails does not hide the other. A source without locks only names client programs, and may fail unnoticed.
type lockSource struct {
	locks  string
	script string
	grants []string
}

const performanceSchemaGrant = "GRANT SELECT ON performance_schema.*"

// programScript names dump and console clients.
var programScript = `SELECT JSON_OBJECT('client', PROCESSLIST_ID, 'program', ATTR_VALUE)
FROM performance_schema.session_connect_attrs
WHERE ATTR_NAME = 'program_name' AND ATTR_VALUE IN ('` + strings.Join(slices.Concat(dumpPrograms, consolePrograms), "', '") + `');
`

// lockSources lists what the engine can publish. MySQL needs performance_schema for row locks anyway, so
// its row script names the programs too.
func lockSources(d dbviewer.Dialect) []lockSource {
	if d == dbviewer.DialectMariaDB {
		return []lockSource{{locks: LocksRow, grants: []string{"GRANT PROCESS ON *.*"}, script: `SELECT JSON_OBJECT('on', 1);
SELECT JSON_OBJECT('waiter', r.trx_mysql_thread_id, 'blocker', b.trx_mysql_thread_id)
FROM information_schema.INNODB_LOCK_WAITS w
JOIN information_schema.INNODB_TRX r ON r.trx_id = w.requesting_trx_id
JOIN information_schema.INNODB_TRX b ON b.trx_id = w.blocking_trx_id;
`}, {script: programScript}}
	}
	return []lockSource{
		{locks: LocksRow, grants: []string{performanceSchemaGrant, "GRANT PROCESS ON *.*"}, script: programScript + `SELECT JSON_OBJECT('on', @@performance_schema);
SELECT JSON_OBJECT('waiter', r.trx_mysql_thread_id, 'blocker', b.trx_mysql_thread_id)
FROM performance_schema.data_lock_waits w
JOIN information_schema.INNODB_TRX r ON r.trx_id = w.REQUESTING_ENGINE_TRANSACTION_ID
JOIN information_schema.INNODB_TRX b ON b.trx_id = w.BLOCKING_ENGINE_TRANSACTION_ID;
`},
		{locks: LocksMetadata, grants: []string{performanceSchemaGrant, "GRANT SELECT, EXECUTE ON sys.*"}, script: `SELECT JSON_OBJECT('on', @@performance_schema = 1 AND EXISTS (
  SELECT 1 FROM performance_schema.setup_instruments WHERE NAME = 'wait/lock/metadata/sql/mdl' AND ENABLED = 'YES'));
SELECT JSON_OBJECT('waiter', waiting_pid, 'blocker', blocking_pid) FROM sys.schema_table_lock_waits WHERE waiting_pid <> blocking_pid;
`},
	}
}

// Client programs as they report themselves. A dump is always protected, a console only from Levelrail's own address.
var (
	dumpPrograms    = []string{"mysqldump", "mysqlpump", "mariadb-dump"}
	consolePrograms = []string{"mysql", "mariadb"}
)

func mysqlCommand(t dbviewer.Target) []string {
	const flags = ` -N -B --raw --default-character-set=utf8mb4`
	if t.External {
		return []string{"sh", "-c", mysqlssl.Case(t.Dialect == dbviewer.DialectMariaDB) + `
BIN=$(command -v mysql || command -v mariadb)
exec "$BIN" --protocol=tcp -h"$EXT_HOST" -P"$EXT_PORT" -u"$EXT_USER" $SSL --connect-timeout=10` + flags}
	}
	// MySQL keeps one extra connection for administrators, which another administrator login may hold.
	return []string{"sh", "-c", `BIN=$(command -v mysql || command -v mariadb); ` +
		`MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}" exec "$BIN" -uroot` + flags}
}

type mysqlRow struct {
	PID       int64  `json:"pid"`
	Boot      int64  `json:"boot"`
	User      string `json:"user"`
	Client    string `json:"client"`
	Database  string `json:"database"`
	Command   string `json:"command"`
	State     string `json:"state"`
	StateSec  int64  `json:"state_sec"`
	Query     string `json:"query"`
	QueryAt   int64  `json:"query_at"`
	XactSec   *int64 `json:"xact_sec"`
	TrxState  string `json:"trx_state"`
	Protected string `json:"protected"`
}

type mysqlWait struct {
	Waiter  int64 `json:"waiter"`
	Blocker int64 `json:"blocker"`
}

// mysqlLockRow is one line of a lock source: whether it is switched on, a client program or a wait.
type mysqlLockRow struct {
	mysqlWait
	On      *sqlBool `json:"on"`
	Client  int64    `json:"client"`
	Program string   `json:"program"`
}

// mysqlLocks is what the lock sources said together.
type mysqlLocks struct {
	waits    []mysqlWait
	programs map[int64]string
	blind    []BlindSpot
	missing  []string
}

func listMySQL(ctx context.Context, t dbviewer.Target, o Options) (Snapshot, error) {
	snap, err := readMySQLSessions(ctx, t, o)
	if err != nil {
		return Snapshot{}, err
	}
	locks := readMySQLLocks(ctx, t, o)
	// A caller that left must not leave its cut off reading for others to see.
	if ctx.Err() != nil {
		return Snapshot{}, fmt.Errorf("dbsessions: %w", dbviewer.ErrTimeout)
	}
	if ids := unlisted(snap, locks.waits); len(ids) > 0 {
		o.first = slices.Concat(o.first, ids)
		if snap, err = readMySQLSessions(ctx, t, o); err != nil {
			return Snapshot{}, err
		}
	}
	snap.Access.BlockingVisible = len(locks.blind) == 0
	snap.Access.BlindSpots = locks.blind
	if t.Dialect == dbviewer.DialectMariaDB {
		// Without a plugin MariaDB never says who holds a metadata lock, so this gap is not a failed reading.
		snap.Access.BlindSpots = append(snap.Access.BlindSpots, BlindSpot{Locks: LocksMetadata, Cause: CauseUnsupported})
	}
	for _, g := range locks.missing {
		if !slices.Contains(snap.Access.Missing, g) {
			snap.Access.Missing = append(snap.Access.Missing, g)
		}
	}
	addWaits(&snap, locks.waits)
	protectPrograms(&snap, locks.programs)
	return snap, nil
}

func readMySQLSessions(ctx context.Context, t dbviewer.Target, o Options) (Snapshot, error) {
	lines, err := run(ctx, t, o, mysqlCommand(t), mysqlPreamble(t.Dialect, o)+mysqlMeta+mysqlSessions(o, t.External))
	if err != nil {
		return Snapshot{}, err
	}
	if len(lines) == 0 {
		return Snapshot{}, &EngineError{Message: "the database returned nothing"}
	}
	return parseMySQL(lines, o.MaxSessions)
}

// readMySQLLocks reads every lock source. A source that fails becomes a blind spot.
func readMySQLLocks(ctx context.Context, t dbviewer.Target, o Options) mysqlLocks {
	out := mysqlLocks{programs: map[int64]string{}}
	for _, src := range lockSources(t.Dialect) {
		lines, err := run(ctx, t, o, mysqlCommand(t), mysqlTimeout(t.Dialect, o)+src.script)
		on, waits := false, []mysqlWait{}
		for _, line := range lines {
			row, rowErr := decodeLine[mysqlLockRow](line)
			switch {
			case rowErr != nil:
				if err == nil {
					err = rowErr
				}
			case row.On != nil:
				on = bool(*row.On)
			case row.Program != "":
				out.programs[row.Client] = row.Program
			default:
				waits = append(waits, row.mysqlWait)
			}
		}
		switch {
		case src.locks == "":
		case err != nil:
			spot := blindSpot(src.locks, err)
			if spot.Cause == CauseNoGrant {
				out.missing = append(out.missing, src.grants...)
			}
			out.blind = append(out.blind, spot)
		case !on:
			out.blind = append(out.blind, BlindSpot{Locks: src.locks, Cause: CauseDisabled})
		}
		// Waits read before a failure are still real.
		out.waits = append(out.waits, waits...)
	}
	return out
}

// blindSpot names why a lock source could not be read, from MySQL's and MariaDB's error numbers.
func blindSpot(locks string, err error) BlindSpot {
	spot := BlindSpot{Locks: locks, Cause: CauseFailed}
	var ee *EngineError
	switch {
	case errors.Is(err, dbviewer.ErrTimeout):
		spot.Cause = CauseTimeout
	case errors.Is(err, ErrConnectionsExhausted):
		spot.Detail = ErrConnectionsExhausted.Error()
	case errors.As(err, &ee):
		spot.Detail = ee.Message
		switch ee.Code {
		case "1044", "1045", "1142", "1143", "1227", "1356", "1370":
			spot.Cause = CauseNoGrant
		case "1049", "1109", "1146":
			spot.Cause = CauseUnsupported
		case "1969", "3024":
			spot.Cause = CauseTimeout
		}
	}
	return spot
}

// unlisted returns the sessions of the waits, blockers first, when at least one is not in the list.
func unlisted(snap Snapshot, waits []mysqlWait) []int64 {
	listed := map[int64]bool{0: true}
	for _, s := range snap.Sessions {
		listed[s.ID] = true
	}
	missing := false
	seen := map[int64]bool{0: true}
	var ids, waiters []int64
	for _, w := range waits {
		missing = missing || !listed[w.Blocker] || !listed[w.Waiter]
		if !seen[w.Blocker] {
			seen[w.Blocker] = true
			ids = append(ids, w.Blocker)
		}
		waiters = append(waiters, w.Waiter)
	}
	if !missing {
		return nil
	}
	for _, id := range waiters {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// protectPrograms marks dumps, and consoles that share Levelrail's login and address. A program name
// belongs to the connection, so it cannot change between this reading and an action.
func protectPrograms(snap *Snapshot, programs map[int64]string) {
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		name := programs[s.ID]
		switch {
		case s.Protected != "":
		case slices.Contains(dumpPrograms, name):
			s.Protected = ProtectedBackup
		case slices.Contains(consolePrograms, name) && s.Client == snap.host && s.User == snap.login:
			s.Protected = ProtectedLevelrail
		}
	}
}

var statementKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return key
})

// statementID is the start second and a hash of the text. The hash is keyed, so a caller who sees only
// masked text cannot test guesses against it.
func statementID(id, startedAt int64, statement string) string {
	mac := hmac.New(sha256.New, statementKey())
	_, _ = fmt.Fprintf(mac, "%d|%s", id, statement)
	return strconv.FormatInt(startedAt, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func parseMySQL(lines [][]byte, maxSessions int) (Snapshot, error) {
	meta, err := decodeLine[metaRow](lines[0])
	if err != nil {
		return Snapshot{}, err
	}
	snap := metaSnapshot(meta)
	if !snap.Access.SeesAll {
		snap.Access.Missing = append(snap.Access.Missing, "GRANT PROCESS ON *.*")
	}
	if !snap.Access.CanSignal {
		snap.Access.Missing = append(snap.Access.Missing, "GRANT CONNECTION_ADMIN ON *.*")
	}
	for _, line := range lines[1:] {
		r, err := decodeLine[mysqlRow](line)
		if err != nil {
			return Snapshot{}, err
		}
		if len(snap.Sessions) == maxSessions {
			snap.Truncated = true
			break
		}
		s := Session{
			ID: r.PID, Started: strconv.FormatInt(r.Boot, 10), User: r.User, Database: r.Database, Client: clientHost(r.Client),
			State: "active", Wait: r.State, StateSeconds: r.StateSec, Statement: r.Query, Protected: r.Protected,
			RollingBack: r.Command == "Killed" || r.TrxState == "ROLLING BACK",
		}
		if r.Query != "" {
			sum := sha256.Sum256([]byte(r.Query))
			s.digest, s.StatementID = hex.EncodeToString(sum[:]), statementID(r.PID, r.QueryAt, r.Query)
		}
		if r.XactSec != nil {
			s.TransactionSeconds = *r.XactSec
		}
		if r.Command == "Sleep" {
			s.State, s.Wait = "idle", ""
			if r.XactSec != nil {
				s.State = "idle in transaction"
			}
		}
		if r.TrxState == "LOCK WAIT" || strings.Contains(strings.ToLower(r.State), "lock") {
			s.WaitType = "Lock"
		}
		snap.Sessions = append(snap.Sessions, s)
	}
	return snap, nil
}

// clientHost drops the port MySQL appends to an address.
func clientHost(host string) string {
	if i := strings.LastIndex(host, ":"); i > 0 {
		return host[:i]
	}
	return host
}

func addWaits(snap *Snapshot, waits []mysqlWait) {
	byID := map[int64]int{}
	for i, s := range snap.Sessions {
		byID[s.ID] = i
	}
	seen := map[mysqlWait]bool{}
	for _, w := range waits {
		if i, ok := byID[w.Waiter]; ok && !seen[w] && w.Waiter != w.Blocker {
			seen[w] = true
			snap.Sessions[i].BlockedBy = append(snap.Sessions[i].BlockedBy, w.Blocker)
		}
	}
}

// actMySQL builds the KILL from the server's own row, in the statement that checks the boot second,
// the protection and the rollback state. id and boot are parsed integers and the digest is hex.
func actMySQL(ctx context.Context, t dbviewer.Target, o Options, action string, sess Session) error {
	boot, err := strconv.ParseInt(sess.Started, 10, 64)
	if err != nil {
		return ErrGone
	}
	verb, match := "KILL CONNECTION ", ""
	if action == ActionCancel {
		second, _, _ := strings.Cut(sess.StatementID, ".")
		startedAt, err := strconv.ParseInt(second, 10, 64)
		if err != nil {
			return ErrStatementChanged
		}
		verb = "KILL QUERY "
		match = fmt.Sprintf("\n  AND ABS(%s - %d) <= %d AND SHA2(CONVERT(%s USING utf8mb4), 256) = '%s'",
			mysqlStatementAt, startedAt, bootSkewSeconds, mysqlStatement, sess.digest)
	}
	script := mysqlPreamble(t.Dialect, o) + fmt.Sprintf(`SET @lr := (SELECT CONCAT('%s', p.ID) %s
WHERE p.ID = %d AND ABS(CAST(@boot AS SIGNED) - %d) <= %d AND p.ID <> CONNECTION_ID()
  AND p.COMMAND <> 'Killed' AND COALESCE(t.trx_state, '') <> 'ROLLING BACK' AND (%s) = ''%s LIMIT 1);
`, verb, mysqlFrom, sess.ID, boot, bootSkewSeconds, mysqlProtected(t.External), match) +
		"SET @run := COALESCE(@lr, 'DO 0');\nPREPARE lr FROM @run;\nEXECUTE lr;\nSELECT IF(@lr IS NULL, 'refused', 'done');\n"
	lines, err := run(ctx, t, o, mysqlCommand(t), script)
	if err != nil {
		return err
	}
	return outcome(action, lines)
}
