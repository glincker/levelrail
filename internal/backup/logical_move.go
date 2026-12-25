package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// LogicalMoveSupported reports whether engine can move between CPU architectures by dump and restore.
func LogicalMoveSupported(engine string) bool {
	// ref: 942ac035ec72
	switch engine {
	case store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB, store.EngineMongoDB:
		return true
	}
	return store.IsRedisFamily(engine)
}

// Logins Levelrail makes itself do not block: the explorer and read logins are recreated on
// next use, copy logins by the copy controller, and the recovery login is a leftover.
const pgOwnRoles = `rolname NOT IN ('levelrail_explorer', 'lr_read', 'levelrail_pitr_adopt') AND rolname !~ '^lr_repl_'`

const pgLogicalBlockersCmd = `q() { psql --no-password -v ON_ERROR_STOP=1 -Atq -U "$POSTGRES_USER" "$@"; }
q "$POSTGRES_USER" -c "SELECT 'database ' || datname FROM pg_database WHERE NOT datistemplate AND datname NOT IN (current_user, 'postgres') UNION ALL SELECT 'role ' || rolname FROM pg_roles WHERE rolname <> current_user AND rolname !~ '^pg_' AND ` + pgOwnRoles + `" &&
q postgres -c "SELECT 'table in the postgres database: ' || schemaname || '.' || tablename FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')"`

// Counting a large table can outlast a statement_timeout set on the server.
const pgLogicalInventoryCmd = `PGOPTIONS="-c statement_timeout=0" exec psql --no-password -v ON_ERROR_STOP=1 -Atq -U "$POSTGRES_USER" "$POSTGRES_USER" -c "SELECT table_schema || '.' || table_name || '=' || (xpath('/row/c/text()', query_to_xml(format('select count(*) as c from %I.%I', table_schema, table_name), false, true, '')))[1]::text FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') ORDER BY 1"`

// The password goes through MYSQL_PWD so it is never an argument of the client.
func mysqlLogicalCmds(client, prefix string) (blockers, inventory string) {
	head := `set -e
export MYSQL_PWD="$` + prefix + `_ROOT_PASSWORD"
q() { ` + client + ` -uroot -N -B "$@"; }
`
	blockers = head + `q -e "SELECT CONCAT('database ', schema_name) FROM information_schema.schemata WHERE schema_name NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys', '$` + prefix + `_DATABASE') UNION ALL SELECT CONCAT('user ', user, '@', host) FROM mysql.user WHERE user NOT IN ('root', 'mysql', 'mysql.sys', 'mysql.session', 'mysql.infoschema', 'mariadb.sys', 'healthcheck', 'PUBLIC', '$` + prefix + `_USER')"`
	inventory = head + `tables=$(q "$` + prefix + `_DATABASE" -e "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' ORDER BY table_name")
printf '%s\n' "$tables" | while IFS= read -r t; do
  [ -n "$t" ] || continue
  n=$(q "$` + prefix + `_DATABASE" -e "SELECT COUNT(*) FROM \` + "`" + `$t\` + "`" + `")
  printf '%s=%s\n' "$t" "$n"
done
q "$` + prefix + `_DATABASE" -e "SELECT CONCAT('views,routines,triggers,events=', (SELECT COUNT(*) FROM information_schema.views WHERE table_schema = DATABASE()), ',', (SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema = DATABASE()), ',', (SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE()), ',', (SELECT COUNT(*) FROM information_schema.events WHERE event_schema = DATABASE()))"`
	return blockers, inventory
}

// mongo authenticates inside the script, so the password stays out of the argument list.
const mongoAuthJS = `db.getSiblingDB("admin").auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD); `

const mongoBlockersJS = mongoAuthJS + `db.getSiblingDB("admin").system.users.find().forEach(function (u) { if (u.user !== process.env.MONGO_INITDB_ROOT_USERNAME) print("user " + u.user) })`

const mongoInventoryJS = mongoAuthJS + `db.getMongo().getDBNames().sort().forEach(function (n) { if (n === "admin" || n === "local" || n === "config") return; var d = db.getSiblingDB(n); d.getCollectionNames().sort().forEach(function (c) { print(n + "." + c + "=" + d.getCollection(c).countDocuments()) }) })`

func logicalCmds(engine string) (blockers, inventory []string, err error) {
	sh := func(s string) []string {
		if s == "" {
			return nil
		}
		return []string{"sh", "-c", s}
	}
	switch engine {
	case store.EnginePostgres:
		return sh(pgLogicalBlockersCmd), sh(pgLogicalInventoryCmd), nil
	case store.EngineMySQL:
		b, i := mysqlLogicalCmds("mysql", "MYSQL")
		return sh(b), sh(i), nil
	case store.EngineMariaDB:
		b, i := mysqlLogicalCmds("mariadb", "MARIADB")
		return sh(b), sh(i), nil
	case store.EngineMongoDB:
		return []string{"mongosh", "--quiet", "--eval", mongoBlockersJS}, []string{"mongosh", "--quiet", "--eval", mongoInventoryJS}, nil
	case store.EngineRedis, store.EngineValkey:
		return nil, sh(redisTLSProbe + ` exec redis-cli $RTLS INFO keyspace`), nil
	case store.EngineKeyDB:
		return nil, sh(redisTLSProbe + ` exec keydb-cli $RTLS INFO keyspace`), nil
	case store.EngineDragonfly:
		return nil, sh(dragonflyTLSProbe + ` exec redis-cli $RTLS INFO keyspace`), nil
	}
	return nil, nil, fmt.Errorf("backup: %s has no logical move path", engine)
}

// LogicalMoveBlockers lists what the engine's dump would leave behind, such as extra databases or users.
func LogicalMoveBlockers(ctx context.Context, rt docker.Runtime, engine, container string) ([]string, error) {
	cmd, _, err := logicalCmds(engine)
	if err != nil || cmd == nil {
		return nil, err
	}
	out, err := execOutput(ctx, rt, container, cmd)
	if err != nil {
		return nil, fmt.Errorf("backup: inspect %s in %q: %w", engine, container, err)
	}
	var found []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			found = append(found, line)
		}
	}
	return found, nil
}

// LogicalInventory is a per table, collection or keyspace count used to verify a restore.
func LogicalInventory(ctx context.Context, rt docker.Runtime, engine, container string) (string, error) {
	_, cmd, err := logicalCmds(engine)
	if err != nil {
		return "", err
	}
	out, err := execOutput(ctx, rt, container, cmd)
	if err != nil {
		return "", fmt.Errorf("backup: count %s in %q: %w", engine, container, err)
	}
	return strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), nil
}

// CompareInventory fails when the restored counts do not match the source.
func CompareInventory(engine, source, restored string) error {
	if !store.IsRedisFamily(engine) {
		if source != restored {
			return fmt.Errorf("counts differ after restore: source %q, target %q", source, restored)
		}
		return nil
	}
	want, got := keyspace(source), keyspace(restored)
	for db, w := range want {
		g := got[db]
		// Keys with an expiry may lapse between the two counts.
		if g.keys > w.keys || g.keys < w.keys-w.expires {
			return fmt.Errorf("%s key count differs after restore: source %d, target %d", db, w.keys, g.keys)
		}
	}
	for db := range got {
		if _, ok := want[db]; !ok {
			return fmt.Errorf("%s exists on the target but not on the source", db)
		}
	}
	return nil
}

type keyCount struct{ keys, expires int }

func keyspace(info string) map[string]keyCount {
	out := map[string]keyCount{}
	for _, line := range strings.Split(info, "\n") {
		db, fields, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.HasPrefix(db, "db") {
			continue
		}
		var c keyCount
		for _, f := range strings.Split(fields, ",") {
			k, v, _ := strings.Cut(f, "=")
			n, _ := strconv.Atoi(v)
			switch k {
			case "keys":
				c.keys = n
			case "expires":
				c.expires = n
			}
		}
		out[db] = c
	}
	return out
}

// LogicalDump is one move's dump and source counts on the control plane's disk.
type LogicalDump struct {
	ID      string
	WorkDir string
}

func (d LogicalDump) path(ext string) string {
	dir := resolveWorkDir(d.WorkDir)
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "node-move-"+filepath.Base(d.ID)+ext)
}

// Complete reports whether a dump was fully written. The counts file is written last.
func (d LogicalDump) Complete() bool {
	_, dumpErr := os.Stat(d.path(".dump"))
	_, invErr := os.Stat(d.path(".inventory"))
	return dumpErr == nil && invErr == nil
}

// Write dumps the running source and records its counts. The file is readable by the owner only.
func (d LogicalDump) Write(ctx context.Context, rt docker.Runtime, engine, container string) (retErr error) {
	d.Remove()
	defer func() {
		if retErr != nil {
			d.Remove()
		}
	}()
	inventory, err := LogicalInventory(ctx, rt, engine, container)
	if err != nil {
		return err
	}
	rc, err := (&ContainerDumper{Runtime: rt}).Dump(ctx, engine, container)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	f, err := os.OpenFile(d.path(".dump"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("backup: create move dump: %w", err)
	}
	_, err = io.Copy(f, rc)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("backup: write move dump of %q: %w", container, err)
	}
	if err := os.WriteFile(d.path(".inventory"), []byte(inventory), 0o600); err != nil {
		return fmt.Errorf("backup: write move counts: %w", err)
	}
	return nil
}

// Restore loads the dump into the target and verifies its counts against the source.
func (d LogicalDump) Restore(ctx context.Context, restorer *ContainerRestorer, engine, container string) error {
	want, err := os.ReadFile(d.path(".inventory"))
	if err != nil {
		return fmt.Errorf("backup: the move dump is gone from the control plane: %w", err)
	}
	f, err := os.Open(d.path(".dump"))
	if err != nil {
		return fmt.Errorf("backup: the move dump is gone from the control plane: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := restorer.Restore(ctx, engine, container, f); err != nil {
		return err
	}
	got, err := LogicalInventory(ctx, restorer.Runtime, engine, container)
	if err != nil {
		return err
	}
	return CompareInventory(engine, string(want), got)
}

// Remove deletes the dump and counts; a missing file is fine.
func (d LogicalDump) Remove() {
	_ = os.Remove(d.path(".dump"))
	_ = os.Remove(d.path(".inventory"))
}
