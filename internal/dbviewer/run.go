package dbviewer

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// timeoutMargin lets the database's own statement timeout fire before the
// client-side context does, so the caller sees a clean database error.
const timeoutMargin = 5 * time.Second

// Run executes a guard-approved statement. write must match the allowWrites
// value the statement was checked with.
func (t Target) Run(ctx context.Context, st Statement, write bool) (Result, error) {
	return t.run(ctx, st.SQL, st.Kind, write)
}

// RunTrusted executes SQL the control plane built itself (introspection,
// table pages). It still runs in a read-only transaction.
func (t Target) RunTrusted(ctx context.Context, sql string) (Result, error) {
	t.Limits = trustedLimits(t.Limits)
	return t.run(ctx, sql, KindQuery, false)
}

// trustedLimits lifts the per-cell cap for internal introspection: its result
// is one large JSON cell, and truncating it mid-document makes it undecodable.
func trustedLimits(l Limits) Limits {
	if l.MaxCellBytes < l.MaxBytes {
		l.MaxCellBytes = l.MaxBytes
	}
	return l
}

// Explain returns the plan for a read statement as text lines (Postgres,
// MySQL, and MariaDB all accept an EXPLAIN prefix).
func (t Target) Explain(ctx context.Context, st Statement, analyze bool) (Result, error) {
	if st.Kind != KindQuery {
		return Result{}, fmt.Errorf("%w: only SELECT statements can be explained", ErrNotAllowed)
	}
	prefix := "EXPLAIN "
	switch {
	case t.Dialect == DialectClickHouse && analyze:
		return Result{}, fmt.Errorf("%w: ClickHouse has no EXPLAIN ANALYZE", ErrNotAllowed)
	case t.Dialect == DialectPostgres && analyze:
		prefix = "EXPLAIN (ANALYZE, BUFFERS) "
	case analyze:
		prefix = "EXPLAIN ANALYZE "
	}
	return t.run(ctx, prefix+st.SQL, KindExplain, false)
}

func (t Target) run(ctx context.Context, sql, kind string, write bool) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, t.Limits.Timeout+timeoutMargin)
	defer cancel()

	var (
		cmd      []string
		script   string
		sentinel string
		mark     string
	)
	refuse := t.SuperuserReads == SuperuserReadsRefuse
	switch t.Dialect {
	case DialectPostgres:
		sentinel = nullSentinel()
		mark = warnMarker()
		cmd = postgresCmd(t.Limits, write, refuse, mark)
		if t.External {
			cmd = postgresExternalCmd(t.Limits, write)
		}
		script = postgresScript(sql, kind, write, t.Limits.MaxRows, sentinel)
		switch {
		case t.External && !write && refuse:
			script = postgresExternalReadGuard(script)
		case t.External && !write:
			script = postgresExternalReadProbe(mark) + script
		}
	case DialectMySQL, DialectMariaDB:
		cmd = mysqlCmd()
		if t.External {
			cmd = mysqlExternalCmd(t.Dialect == DialectMariaDB)
		}
		script = mysqlScript(sql, write, t.Limits.Timeout, t.Dialect == DialectMariaDB)
	case DialectClickHouse:
		if write {
			return Result{}, errClickHouseReadOnly
		}
		if t.ReaderPassword == "" {
			return Result{}, errClickHouseReader
		}
		cmd, script = clickhouseCmd(t.Limits), t.ReaderPassword+"\n"+sql
	default:
		return Result{}, fmt.Errorf("dbviewer: unsupported dialect %q", t.Dialect)
	}

	start := time.Now()
	rc, err := t.Exec.ExecWithInput(ctx, t.ContainerID, cmd, strings.NewReader(script))
	if err != nil {
		return Result{}, wrapExecError(ctx, err)
	}
	defer func() { _ = rc.Close() }()

	var (
		res    Result
		body   io.Reader = rc
		warned bool
	)
	switch t.Dialect {
	case DialectPostgres:
		br := bufio.NewReader(rc)
		warned = takeWarnMarker(br, mark)
		body = br
		res, err = parseCSV(br, sentinel, t.Limits)
	case DialectClickHouse:
		res, err = parseJSONRows(rc, t.Limits)
	default:
		res, err = parseXML(rc, t.Limits)
	}
	if err == nil && !res.Truncated {
		_, err = io.Copy(io.Discard, body)
	}
	if warned {
		res.Warnings = append(res.Warnings, privilegedReadWarning(t.External))
	}
	res.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		return Result{}, t.readError(ctx, err)
	}
	return res, nil
}

// readError turns a refused reader login into a message that says why.
func (t Target) readError(ctx context.Context, err error) error {
	var exit *docker.ExecExitError
	if t.Dialect == DialectClickHouse && errors.As(err, &exit) && exit.ExitCode == clickhouseOpenExit {
		return ErrClickHouseForeignUser
	}
	err = wrapExecError(ctx, err)
	var qe *QueryError
	if t.Dialect != DialectClickHouse || !errors.As(err, &qe) {
		return err
	}
	if !strings.Contains(qe.Message, ExplorerRole+": Authentication failed") {
		return err
	}
	// Only the user's definition is read as the admin here, never any data.
	if state, probeErr := probeClickHouseReader(ctx, t.Exec, t.ContainerID, t.ReaderPassword, t.Limits); probeErr == nil && state.exists && !state.ours {
		return ErrClickHouseForeignUser
	}
	return errClickHouseReader
}

// SuperuserReadsWarn and SuperuserReadsRefuse are the values of the
// explorer.external_superuser_reads setting; an empty mode means warn.
const (
	SuperuserReadsWarn   = "warn"
	SuperuserReadsRefuse = "refuse"
)

// warnMarker is a per-run line the script prints before any result output
// when a read runs with full rights; random so query output cannot forge it.
func warnMarker() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "lr-privileged-read-" + hex.EncodeToString(b)
}

func takeWarnMarker(br *bufio.Reader, mark string) bool {
	head, err := br.Peek(len(mark) + 1)
	if err != nil || string(head) != mark+"\n" {
		return false
	}
	_, _ = br.Discard(len(head))
	return true
}

func privilegedReadWarning(external bool) string {
	if external {
		return "This read ran as a superuser or a login with server file rights, protected by the SQL guard only. Register a read-only login, or set explorer.external_superuser_reads to refuse to block such reads."
	}
	return "The read-only explorer role could not be prepared, so this read ran as the database superuser, protected by the SQL guard only. Set explorer.external_superuser_reads to refuse to block such reads."
}

func nullSentinel() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "~null:" + hex.EncodeToString(b) + "~"
}

// postgresCmd execs psql over the container's local trust socket, the same
// way the dump path does. PGOPTIONS makes every transaction read-only by
// default even if a statement escaped its explicit BEGIN READ ONLY.
// Writes keep the image superuser; reads log in as ExplorerRole, which the
// superuser session only ensures and never runs caller SQL in. In warn mode a
// failed ensure falls back to the superuser and prints mark first.
func postgresCmd(lim Limits, write, refuse bool, mark string) []string {
	ro := "on"
	if write {
		ro = "off"
	}
	opts := fmt.Sprintf("-c default_transaction_read_only=%s -c statement_timeout=%d -c lock_timeout=%d -c idle_in_transaction_session_timeout=%d -c standard_conforming_strings=on",
		ro, lim.Timeout.Milliseconds(), lim.Timeout.Milliseconds(), 2*lim.Timeout.Milliseconds())
	if write {
		return []string{"sh", "-c", `PGOPTIONS="` + opts + `" exec psql -X -q --no-password --csv -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}
	}
	// The ensure SQL travels as $1 so the shell never parses it; it is a
	// constant and carries no caller input.
	if !refuse {
		return []string{"sh", "-c",
			`if psql -X -q --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -c "$1" "$POSTGRES_USER" >/dev/null; then U=` + ExplorerRole + `; ` +
				`else printf '%s\n' "$2"; U="$POSTGRES_USER"; fi; ` +
				`PGOPTIONS="` + opts + `" exec psql -X -q --no-password --csv -v ON_ERROR_STOP=1 -U "$U" "$POSTGRES_USER"`,
			"sh", postgresEnsureExplorerRole, mark}
	}
	return []string{"sh", "-c",
		`psql -X -q --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -c "$1" "$POSTGRES_USER" >/dev/null || ` +
			`{ echo "levelrail: could not prepare the read-only explorer role; check that the database is a managed Postgres with its default superuser" >&2; exit 1; }; ` +
			`PGOPTIONS="` + opts + `" exec psql -X -q --no-password --csv -v ON_ERROR_STOP=1 -U ` + ExplorerRole + ` "$POSTGRES_USER"`,
		"sh", postgresEnsureExplorerRole}
}

// ExplorerRole is the login explorer reads run as on managed Postgres and
// ClickHouse. On Postgres: no superuser, read access through pg_read_all_data.
const ExplorerRole = "levelrail_explorer"

// postgresEnsureExplorerRole is idempotent and only writes the catalog when
// something drifted, so running it before every read stays cheap. Servers
// older than 14 lack pg_read_all_data and get per-object SELECT grants.
const postgresEnsureExplorerRole = `DO $lr$
DECLARE r record;
BEGIN
  BEGIN
    CREATE ROLE ` + ExplorerRole + ` LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT;
  EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL;
  END;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '` + ExplorerRole + `' AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls OR NOT rolcanlogin)) THEN
    ALTER ROLE ` + ExplorerRole + ` LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
  END IF;
  FOR r IN SELECT DISTINCT g.rolname FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
    WHERE u.rolname = '` + ExplorerRole + `' AND g.rolname <> 'pg_read_all_data' LOOP
    EXECUTE format('REVOKE %I FROM ` + ExplorerRole + `', r.rolname);
  END LOOP;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'pg_read_all_data') THEN
    IF NOT pg_has_role('` + ExplorerRole + `', 'pg_read_all_data', 'MEMBER') THEN
      GRANT pg_read_all_data TO ` + ExplorerRole + `;
    END IF;
  ELSE
    FOR r IN SELECT n.nspname FROM pg_namespace n WHERE n.nspname NOT LIKE 'pg!_%' ESCAPE '!' AND n.nspname <> 'information_schema'
      AND NOT has_schema_privilege('` + ExplorerRole + `', n.oid, 'USAGE') LOOP
      EXECUTE format('GRANT USAGE ON SCHEMA %I TO ` + ExplorerRole + `', r.nspname);
    END LOOP;
    FOR r IN SELECT c.oid::regclass::text AS rel FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
      WHERE c.relkind IN ('r','v','m','p','f') AND n.nspname NOT LIKE 'pg!_%' ESCAPE '!' AND n.nspname <> 'information_schema'
      AND NOT has_table_privilege('` + ExplorerRole + `', c.oid, 'SELECT') LOOP
      EXECUTE 'GRANT SELECT ON ' || r.rel || ' TO ` + ExplorerRole + `';
    END LOOP;
  END IF;
END
$lr$;`

// postgresExternalReadProbe prints mark when the external login is
// privileged. \gset keeps the check out of the CSV result.
func postgresExternalReadProbe(mark string) string {
	return `SELECT CASE WHEN ` + privilegedLoginSQL + ` THEN 'true' ELSE 'false' END AS lr_privileged \gset
\if :lr_privileged
\echo '` + mark + `'
\endif
`
}

const privilegedLoginSQL = `(EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user AND rolsuper)
    OR EXISTS (SELECT 1 FROM pg_roles g WHERE g.rolname IN ('pg_read_server_files','pg_execute_server_program') AND pg_has_role(current_user, g.oid, 'USAGE')))`

// postgresExternalReadGuard refuses reads when the registered external login
// is a superuser or holds file and program rights: there the platform cannot
// drop privileges, so it fails closed instead of trusting the deny list.
func postgresExternalReadGuard(script string) string {
	const check = `DO $lr$ BEGIN
  IF ` + privilegedLoginSQL + ` THEN
    RAISE EXCEPTION 'levelrail: explorer reads need a non-superuser login without server file rights; register a read-only login for this database or set explorer.external_superuser_reads to warn';
  END IF;
END $lr$;
`
	return strings.Replace(script, "BEGIN READ ONLY;\n", "BEGIN READ ONLY;\n"+check, 1)
}

func postgresScript(sql, kind string, write bool, maxRows int, sentinel string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\\pset null '%s'\n", sentinel)
	switch {
	case write:
		b.WriteString("BEGIN;\n")
		b.WriteString(sql + "\n;\n")
		b.WriteString("COMMIT;\n")
	case kind == KindQuery:
		b.WriteString("BEGIN READ ONLY;\n")
		b.WriteString("DECLARE lr_cursor NO SCROLL CURSOR FOR\n" + sql + "\n;\n")
		fmt.Fprintf(&b, "FETCH FORWARD %d FROM lr_cursor;\n", maxRows+1)
		b.WriteString("ROLLBACK;\n")
	default:
		b.WriteString("BEGIN READ ONLY;\n")
		b.WriteString(sql + "\n;\n")
		b.WriteString("ROLLBACK;\n")
	}
	return b.String()
}

// mysqlCmd reads the root password from the container's own environment
// into MYSQL_PWD so it never appears in an argument list.
func mysqlCmd() []string {
	return []string{"sh", "-c", `BIN=$(command -v mysql || command -v mariadb); ` +
		`MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}" exec "$BIN" -uroot --xml --skip-pager ` +
		`--default-character-set=utf8mb4 "${MYSQL_DATABASE:-$MARIADB_DATABASE}"`}
}

func mysqlScript(sql string, write bool, timeout time.Duration, mariadb bool) string {
	var b strings.Builder
	if mariadb {
		fmt.Fprintf(&b, "SET SESSION max_statement_time=%.3f;\n", timeout.Seconds())
	} else {
		fmt.Fprintf(&b, "SET SESSION MAX_EXECUTION_TIME=%d;\n", timeout.Milliseconds())
	}
	if write {
		b.WriteString("START TRANSACTION;\n" + sql + "\n;\nCOMMIT;\n")
		return b.String()
	}
	b.WriteString("START TRANSACTION READ ONLY;\n" + sql + "\n;\nROLLBACK;\n")
	return b.String()
}
