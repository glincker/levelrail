package backup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// A server with several databases dumps as one SQL stream split by "-- levelrail:<nonce> ..." lines.
// The nonce keeps stored row text from passing as a marker, and main comes last so the engine's
// completion trailer still ends the object.
const (
	multiHeader      = "-- levelrail-multi "
	multiMarker      = "-- levelrail:"
	sectionGlobals   = "globals"
	sectionDatabase  = "database"
	sectionAfter     = "after"
	sectionMain      = "main"
	maxListOutput    = 1 << 20
	restoreDBPrefix  = "lr_restore_"
	listStartMarker  = "lrstart"
	listEndMarker    = "lrend"
	multiNonceBytes  = 16
	listFieldsPerRow = 3
)

// sqlDump holds the commands one engine needs to dump every database.
type sqlDump struct {
	main    []string
	list    []string
	globals []string
	extra   func(name string) []string
	// after is nil when the engine needs no database level statements.
	after func(name string) []string
}

const pgPsql = `psql --no-password -X -Atq -v ON_ERROR_STOP=1 -U "$POSTGRES_USER"`

var pgListCmd = []string{"sh", "-c", `set -e
n=$(` + pgPsql + ` -d postgres -c "SELECT count(*) FROM pg_class c JOIN pg_namespace s ON s.oid=c.relnamespace WHERE s.nspname !~ '^pg_' AND s.nspname <> 'information_schema'")
echo ` + listStartMarker + `
` + pgPsql + ` -d "$POSTGRES_USER" -v other="$n" <<'SQL'
SELECT CASE WHEN d.datname = current_database() THEN 'main' ELSE 'db' END || E'\t' || translate(encode(convert_to(d.datname, 'UTF8'), 'base64'), E'\n', '') || E'\t' ||
  (SELECT count(*) FROM pg_roles r WHERE r.rolcanlogin AND NOT r.rolsuper AND (r.oid = d.datdba OR has_database_privilege(r.oid, d.oid, 'CONNECT')))
FROM pg_database d
WHERE NOT d.datistemplate AND d.datallowconn AND d.datname !~ '^` + restoreDBPrefix + `'
  AND (d.datname <> 'postgres' OR :other > 0 OR d.datname = current_database())
ORDER BY d.datname;
SQL
echo ` + listEndMarker}

// Superuser roles become logins nobody can use, so a restore never grants more than it found.
var pgGlobalsCmd = []string{"sh", "-c", `exec ` + pgPsql + ` -d "$POSTGRES_USER" <<'SQL'
SELECT format('SELECT %L WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %L) \gexec',
  format('CREATE ROLE %I %s', rolname,
    CASE WHEN rolcanlogin AND NOT rolsuper THEN 'LOGIN' ELSE 'NOLOGIN' END ||
    CASE WHEN NOT rolsuper AND rolpassword IS NOT NULL THEN format(' PASSWORD %L', rolpassword) ELSE '' END),
  rolname)
FROM pg_authid WHERE rolname !~ '^pg_' ORDER BY rolname;
SELECT format('GRANT %I TO %I;', r.rolname, m.rolname) FROM pg_auth_members a
  JOIN pg_authid r ON r.oid = a.roleid JOIN pg_authid m ON m.oid = a.member
  WHERE r.rolname !~ '^pg_' AND NOT r.rolsuper AND NOT m.rolsuper;
SQL`}

func pgExtraDumpCmd(name string) []string {
	// ref: d5e225f0379d
	return []string{"sh", "-c", `exec pg_dump --no-password -U "$POSTGRES_USER" -- "$1"`, "sh", name}
}

func pgAfterCmd(name string) []string {
	return []string{"sh", "-c", `exec ` + pgPsql + ` -d "$POSTGRES_USER" -v n="$1" <<'SQL'
SELECT format('ALTER DATABASE %I OWNER TO %I;', d.datname, r.rolname) FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE d.datname = :'n';
SELECT format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC;', d.datname) FROM pg_database d WHERE d.datname = :'n'
  AND NOT EXISTS (SELECT 1 FROM aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a WHERE a.grantee = 0 AND a.privilege_type = 'CONNECT');
SELECT format('GRANT %s ON DATABASE %I TO %I;', a.privilege_type, d.datname, r.rolname)
  FROM pg_database d CROSS JOIN LATERAL aclexplode(d.datacl) a JOIN pg_roles r ON r.oid = a.grantee
  WHERE d.datname = :'n' AND a.grantee <> d.datdba;
SQL`, "sh", name}
}

// mysqlFlavor names what differs between the MySQL and MariaDB images.
type mysqlFlavor struct {
	client, dump, rootEnv, dbEnv, userEnv, session string
}

var (
	mysqlTools   = mysqlFlavor{client: "mysql", dump: "mysqldump", rootEnv: "MYSQL_ROOT_PASSWORD", dbEnv: "MYSQL_DATABASE", userEnv: "MYSQL_USER", session: "SET SESSION print_identified_with_as_hex=1; "}
	mariadbTools = mysqlFlavor{client: "mariadb", dump: "mariadb-dump", rootEnv: "MARIADB_ROOT_PASSWORD", dbEnv: "MARIADB_DATABASE", userEnv: "MARIADB_USER"}
)

func (f mysqlFlavor) prelude() string {
	return `export MYSQL_PWD="$` + f.rootEnv + `"; `
}

func (f mysqlFlavor) listCmd() []string {
	return []string{"sh", "-c", f.prelude() + `set -e
rows=$(` + f.client + ` -uroot -N -r -B <<'SQL'
SELECT CONCAT('db', CHAR(9), REPLACE(TO_BASE64(s.schema_name), CHAR(10), ''), CHAR(9),
  (SELECT COUNT(DISTINCT d.User, d.Host) FROM mysql.db d WHERE REPLACE(d.Db, CHAR(92), '') = s.schema_name))
FROM information_schema.schemata s
WHERE s.schema_name NOT IN ('mysql', 'information_schema', 'performance_schema', 'sys')
  AND LEFT(s.schema_name, ` + strconv.Itoa(len(restoreDBPrefix)) + `) <> '` + restoreDBPrefix + `'
ORDER BY s.schema_name;
SQL
)
echo ` + listStartMarker + `
printf 'main\t%s\t0\n' "$(printf %s "$` + f.dbEnv + `" | base64 | tr -d '\n')"
printf '%s\n' "$rows"
echo ` + listEndMarker}
}

func (f mysqlFlavor) globalsCmd() []string {
	sql := f.client + ` -uroot -N -r -B -e `
	return []string{"sh", "-c", f.prelude() + `list=$(` + sql + `"SELECT CONCAT(QUOTE(User), '@', QUOTE(Host)) FROM mysql.user WHERE User NOT IN ('', 'root', 'mysql.sys', 'mysql.session', 'mysql.infoschema', 'mariadb.sys', 'healthcheck') AND User <> '$` + f.userEnv + `' AND Host <> ''") || exit 1
printf '%s\n' "$list" | while IFS= read -r a; do
  [ -n "$a" ] || continue
  c=$(` + sql + `"` + f.session + `SHOW CREATE USER $a") || exit 1
  printf '%s;\n' "$c" | sed 's/^CREATE USER /CREATE USER IF NOT EXISTS /'
  g=$(` + sql + `"SHOW GRANTS FOR $a") || exit 1
  printf '%s\n' "$g" | sed 's/$/;/'
done`}
}

// extraCmd keeps the schema's character set, which a single schema dump does not carry.
func (f mysqlFlavor) extraCmd(name string) []string {
	return []string{"sh", "-c", f.prelude() + `set -e
cs=$(` + f.client + ` -uroot -N -B -e 'SELECT default_character_set_name, default_collation_name FROM information_schema.schemata WHERE schema_name = DATABASE()' -- "$1")
set -- "$1" $cs
printf 'ALTER DATABASE CHARACTER SET %s COLLATE %s;\n' "$2" "$3"
exec ` + f.dump + ` -uroot --routines --events -- "$1"`, "sh", name}
}

func sqlDumpFor(engine string) (sqlDump, bool) {
	switch engine {
	case store.EnginePostgres:
		return sqlDump{main: postgresDumpCmd, list: pgListCmd, globals: pgGlobalsCmd, extra: pgExtraDumpCmd, after: pgAfterCmd}, true
	case store.EngineMySQL:
		return sqlDump{main: mysqlDumpCmd, list: mysqlTools.listCmd(), globals: mysqlTools.globalsCmd(), extra: mysqlTools.extraCmd}, true
	case store.EngineMariaDB:
		return sqlDump{main: mariadbDumpCmd, list: mariadbTools.listCmd(), globals: mariadbTools.globalsCmd(), extra: mariadbTools.extraCmd}, true
	}
	return sqlDump{}, false
}

type listedDatabase struct {
	name   string
	logins int
}

func (d *ContainerDumper) listDatabases(ctx context.Context, containerName string, cmd []string) (listedDatabase, []listedDatabase, error) {
	rc, err := d.Runtime.ExecWithInput(ctx, containerName, cmd, strings.NewReader(""))
	if err != nil {
		return listedDatabase{}, nil, fmt.Errorf("list databases: %w", err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, maxListOutput))
	if err != nil {
		return listedDatabase{}, nil, fmt.Errorf("list databases: %w", err)
	}
	return parseDatabaseList(string(out))
}

// parseDatabaseList refuses a cut off list: a missing name would be a database silently left out.
func parseDatabaseList(out string) (listedDatabase, []listedDatabase, error) {
	var main listedDatabase
	var all []listedDatabase
	started, ended := false, false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case line == listStartMarker:
			started = true
		case line == listEndMarker:
			ended = true
		case line == "" || !started || ended:
		default:
			f := strings.Split(line, "\t")
			if len(f) != listFieldsPerRow {
				return main, nil, errors.New("list databases: unexpected output")
			}
			name, err := base64.StdEncoding.DecodeString(f[1])
			if err != nil {
				return main, nil, errors.New("list databases: unreadable name")
			}
			logins, err := strconv.Atoi(f[2])
			if err != nil {
				return main, nil, errors.New("list databases: unreadable login count")
			}
			entry := listedDatabase{name: string(name), logins: logins}
			if f[0] == sectionMain {
				main = entry
			} else {
				all = append(all, entry)
			}
		}
	}
	if !started || !ended || main.name == "" {
		return main, nil, errors.New("list databases: the list is incomplete")
	}
	extras := make([]listedDatabase, 0, len(all))
	for _, e := range all {
		if e.name == main.name {
			main.logins = e.logins
			continue
		}
		// pg_dump and psql read these as connection strings, not names.
		if strings.Contains(e.name, "=") || strings.Contains(e.name, "://") {
			return main, nil, fmt.Errorf("database %q has a name that cannot be backed up, rename it", e.name)
		}
		extras = append(extras, e)
	}
	return main, extras, nil
}

// dumpPart is one piece of the combined stream, opened only when the reader reaches it.
type dumpPart struct {
	marker string
	open   func() (io.ReadCloser, error)
	// content is the index in multiDump.contents these bytes count toward, or -1.
	content int
	label   string
}

// multiDump concatenates parts and measures each database as it streams.
type multiDump struct {
	parts    []dumpPart
	cur      io.ReadCloser
	pending  string
	index    int
	sum      hash.Hash
	contents []store.BackupDatabaseContent
}

func (m *multiDump) Read(p []byte) (int, error) {
	for {
		if m.pending != "" {
			n := copy(p, m.pending)
			m.pending = m.pending[n:]
			return n, nil
		}
		if m.index >= len(m.parts) {
			return 0, io.EOF
		}
		part := m.parts[m.index]
		if m.cur == nil {
			rc, err := part.open()
			if err != nil {
				return 0, fmt.Errorf("back up %s: %w", part.label, err)
			}
			m.cur, m.sum = rc, sha256.New()
			if part.marker != "" {
				m.pending = part.marker
				continue
			}
		}
		n, err := m.cur.Read(p)
		if n > 0 && part.content >= 0 {
			m.contents[part.content].Bytes += int64(n)
			_, _ = m.sum.Write(p[:n])
		}
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, io.EOF) {
			return n, fmt.Errorf("back up %s: %w", part.label, err)
		}
		if part.content >= 0 {
			m.contents[part.content].Checksum = hex.EncodeToString(m.sum.Sum(nil))
		}
		_ = m.cur.Close()
		m.cur = nil
		m.index++
		if n > 0 {
			return n, nil
		}
	}
}

// Close implements io.Closer.
func (m *multiDump) Close() error {
	if m.cur != nil {
		return m.cur.Close()
	}
	return nil
}

// Contents reports what the stream held, complete once it was read to the end.
func (m *multiDump) Contents() []store.BackupDatabaseContent { return m.contents }

// dumpSQL dumps the main database, plus every other one and the logins when there are any.
func (d *ContainerDumper) dumpSQL(ctx context.Context, containerName string, s sqlDump) (io.ReadCloser, error) {
	main, extras, err := d.listDatabases(ctx, containerName, s.list)
	if err != nil {
		return nil, err
	}
	exec := func(cmd []string) func() (io.ReadCloser, error) {
		return func() (io.ReadCloser, error) { return d.Runtime.Exec(ctx, containerName, cmd) }
	}
	m := &multiDump{contents: []store.BackupDatabaseContent{{Database: main.name, Main: true, Logins: main.logins}}}
	mainPart := dumpPart{open: exec(s.main), content: 0, label: fmt.Sprintf("database %q", main.name)}
	if len(extras) == 0 {
		// One database keeps the plain dump format, opened now so a failure is reported at once.
		rc, err := mainPart.open()
		if err != nil {
			return nil, err
		}
		mainPart.open = func() (io.ReadCloser, error) { return rc, nil }
		m.parts = []dumpPart{mainPart}
		m.cur, m.sum = rc, sha256.New()
		return m, nil
	}

	raw := make([]byte, multiNonceBytes)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("dump marker: %w", err)
	}
	nonce := hex.EncodeToString(raw)
	marker := func(kind, name string) string {
		return "\n" + multiMarker + nonce + " " + kind + " " + base64.StdEncoding.EncodeToString([]byte(name)) + "\n"
	}
	m.pending = multiHeader + nonce
	m.parts = []dumpPart{{marker: marker(sectionGlobals, ""), open: exec(s.globals), content: -1, label: "logins"}}
	for _, e := range extras {
		m.contents = append(m.contents, store.BackupDatabaseContent{Database: e.name, Logins: e.logins})
		label := fmt.Sprintf("database %q", e.name)
		m.parts = append(m.parts, dumpPart{marker: marker(sectionDatabase, e.name), open: exec(s.extra(e.name)), content: len(m.contents) - 1, label: label})
		if s.after != nil {
			m.parts = append(m.parts, dumpPart{marker: marker(sectionAfter, e.name), open: exec(s.after(e.name)), content: -1, label: label})
		}
	}
	mainPart.marker = marker(sectionMain, main.name)
	m.parts = append(m.parts, mainPart)
	return m, nil
}
