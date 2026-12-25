package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbparams"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const (
	mysqlDataMount           = "/var/lib/mysql"
	mysqlDumpCompletePrefix  = "-- Dump completed"
	upgradeTargetNamePattern = "db-%s-upgrade-dst-%s"
	// mysqlAllSchemaPrivileges is how many rows GRANT ALL on a schema shows on MySQL 8.0, the smallest set.
	mysqlAllSchemaPrivileges = 18
)

// mysqlStdinScript reads the root password from the first stdin line, so it is never an argument.
const mysqlStdinScript = `IFS= read -r MYSQL_PWD; export MYSQL_PWD; CLI=$(command -v mariadb || command -v mysql) || exit 127; exec "$CLI" -uroot --batch --skip-column-names`

var (
	charsetNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	intWidthPattern    = regexp.MustCompile(`\b(tinyint|smallint|mediumint|int|bigint|year)\(\d+\)`)
	utf8AliasPattern   = regexp.MustCompile(`\butf8_`)
)

// PreflightMajorUpgrade lists why a MySQL or MariaDB upgrade would lose something or is not
// supported, read from the running server. It changes nothing. Other engines report nothing.
func (r *MajorUpgradeRunner) PreflightMajorUpgrade(ctx context.Context, databaseName, toVersion string) ([]string, error) {
	// ref: 4302bbdfb70f
	desired, err := r.Store.GetDesiredDatabase(ctx, databaseName)
	if err != nil {
		return nil, fmt.Errorf("load database %q: %w", databaseName, err)
	}
	if !database.IsMySQLFamily(desired.Engine) {
		return nil, nil
	}
	_, reasons, err := r.preflightMySQL(ctx, desired, toVersion)
	return reasons, err
}

func (r *MajorUpgradeRunner) preflightMySQL(ctx context.Context, desired *store.DesiredDatabase, toVersion string) (liveVersion string, reasons []string, err error) {
	if desired.PITREnabled {
		return "", []string{"point-in-time restore is enabled: disable it first"}, nil
	}
	container := database.ContainerName(desired.Name)
	state, err := r.Runtime.InspectByName(ctx, container)
	if err != nil {
		return "", nil, fmt.Errorf("inspect %q: %w", container, err)
	}
	if state == nil || !state.Running {
		return "", []string{"the database is not running: start it first, so it can be inspected before the upgrade"}, nil
	}
	password, err := r.password(ctx, desired.Engine, desired.Name)
	if err != nil {
		return "", nil, err
	}
	liveVersion, err = r.mysqlVersion(ctx, container, password)
	if err != nil {
		return "", nil, fmt.Errorf("log in to the running database: %w", err)
	}
	if err := database.CheckSeriesUpgrade(desired.Engine, liveVersion, toVersion); err != nil {
		return liveVersion, []string{err.Error()}, nil
	}
	blockers, err := r.mysqlBlockers(ctx, desired.Engine, desired.Name, container, password)
	if err != nil {
		return liveVersion, nil, err
	}
	if len(blockers) > 0 {
		reasons = append(reasons, blockersMessage(blockers))
	}
	return liveVersion, reasons, nil
}

func blockersMessage(blockers []string) string {
	return "the dump would lose or change this, because it covers only the managed schema and its owner login: " + strings.Join(blockers, "; ") +
		". Remove or convert it first"
}

// upgradeMySQL loads the dump into a private container on the new version, checks it there, and
// only then hands the volume to the managed database, so no app sees a half restored server.
func (r *MajorUpgradeRunner) upgradeMySQL(ctx context.Context, run *upgradeRun, desired *store.DesiredDatabase) error {
	if err := r.phase(ctx, run, phasePreflight); err != nil {
		return err
	}
	if err := checkDiskSpace(resolveWorkDir(r.WorkDir)); err != nil {
		return err
	}
	liveVersion, reasons, err := r.preflightMySQL(ctx, desired, run.to)
	if err != nil {
		return err
	}
	if len(reasons) > 0 {
		return errors.New(strings.Join(reasons, "; "))
	}
	if err := r.checkTargetImage(ctx, run); err != nil {
		return err
	}
	password, err := r.password(ctx, run.engine, run.name)
	if err != nil {
		return err
	}
	if err := r.takeOffline(ctx, run); err != nil {
		return err
	}

	if err := r.phase(ctx, run, phaseDump); err != nil {
		return err
	}
	args := dbparams.Args(run.engine, desired.EngineParams.Map(), dbparams.Limits{})
	src, err := r.dumpMySQLSnapshot(ctx, run, password, liveVersion, args)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(src.path) }()

	if err := r.checkOffline(ctx, run); err != nil {
		return err
	}
	if err := r.phase(ctx, run, phaseWipe); err != nil {
		return err
	}
	run.wiped = true
	if err := r.wipeVolume(ctx, run.dataVolume); err != nil {
		return err
	}
	if err := r.loadMySQLTarget(ctx, run, password, args, src); err != nil {
		return err
	}

	return r.handOver(ctx, run, run.to, phaseHandover)
}

type mysqlDump struct {
	path, inventory, schema string
	charset, collation      string
}

func (r *MajorUpgradeRunner) dumpMySQLSnapshot(ctx context.Context, run *upgradeRun, password, liveVersion string, args []string) (d mysqlDump, err error) {
	name := fmt.Sprintf(upgradeSourceNamePattern, run.name, shortID(run.id))
	id, err := r.startMySQLHelper(ctx, run, name, run.from, run.snapshot, password, args)
	if id != "" {
		defer func() { r.dropHelper(context.WithoutCancel(ctx), id) }()
	}
	if err != nil {
		return d, fmt.Errorf("old server on the snapshot did not start: %w", err)
	}
	version, err := r.mysqlVersion(ctx, name, password)
	if err != nil {
		return d, err
	}
	if releaseNumber(version) != releaseNumber(liveVersion) {
		return d, fmt.Errorf("image tag %s now starts version %s but the database ran %s: pin the exact version first, since the rollback would start the wrong one", run.from, version, liveVersion)
	}
	// Checked again on the frozen copy: a login or schema may have appeared since the preflight.
	blockers, err := r.mysqlBlockers(ctx, run.engine, run.name, name, password)
	if err != nil {
		return d, err
	}
	if len(blockers) > 0 {
		return d, errors.New(blockersMessage(blockers))
	}
	if d.inventory, err = LogicalInventory(ctx, r.Runtime, run.engine, name); err != nil {
		return d, err
	}
	if d.schema, err = r.mysqlSchemaPrint(ctx, run.name, name, password); err != nil {
		return d, err
	}
	out, err := r.mysqlSQL(ctx, name, password, "SELECT default_character_set_name, default_collation_name FROM information_schema.schemata WHERE schema_name = "+mysqlLiteral(run.name)+";")
	if err != nil {
		return d, fmt.Errorf("read the schema's character set: %w", err)
	}
	fields := strings.Fields(out)
	if len(fields) != 2 || !charsetNamePattern.MatchString(fields[0]) || !charsetNamePattern.MatchString(fields[1]) {
		return d, fmt.Errorf("schema %q has no readable character set", run.name)
	}
	d.charset, d.collation = fields[0], fields[1]

	f, err := os.CreateTemp(resolveWorkDir(r.WorkDir), "major-upgrade-*.sql")
	if err != nil {
		return d, fmt.Errorf("create dump file: %w", err)
	}
	d.path = f.Name()
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Remove(d.path)
		}
	}()
	rc, err := r.Dumper.Dump(ctx, run.engine, name)
	if err != nil {
		return d, fmt.Errorf("dump old server: %w", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err = io.Copy(f, rc); err != nil {
		return d, fmt.Errorf("dump old server: %w", err)
	}
	return d, mysqlDumpIsComplete(f)
}

// loadMySQLTarget fills the wiped live volume from a private container on the new version and
// stops it cleanly. Nothing but this runner can reach that container.
func (r *MajorUpgradeRunner) loadMySQLTarget(ctx context.Context, run *upgradeRun, password string, args []string, src mysqlDump) error {
	if err := r.phase(ctx, run, phaseRestore); err != nil {
		return err
	}
	name := fmt.Sprintf(upgradeTargetNamePattern, run.name, shortID(run.id))
	id, err := r.startMySQLHelper(ctx, run, name, run.to, run.dataVolume, password, args)
	if id != "" {
		defer func() { r.dropHelper(context.WithoutCancel(ctx), id) }()
	}
	if err != nil {
		return fmt.Errorf("version %s did not start: %w", run.to, err)
	}
	f, err := os.Open(src.path)
	if err != nil {
		return fmt.Errorf("open dump: %w", err)
	}
	defer func() { _ = f.Close() }()
	// A single schema dump carries no CREATE DATABASE, so the schema default would follow the new server.
	head := fmt.Sprintf("ALTER DATABASE CHARACTER SET %s COLLATE %s;\n", src.charset, src.collation)
	if err := r.Restorer.Restore(ctx, run.engine, name, io.MultiReader(strings.NewReader(head), f)); err != nil {
		return fmt.Errorf("restore into version %s: %w", run.to, err)
	}

	if err := r.phase(ctx, run, phaseVerify); err != nil {
		return err
	}
	if err := r.checkMySQLSeries(ctx, name, password, run.to); err != nil {
		return err
	}
	inventory, err := LogicalInventory(ctx, r.Runtime, run.engine, name)
	if err != nil {
		return err
	}
	if err := CompareInventory(run.engine, src.inventory, inventory); err != nil {
		return err
	}
	schema, err := r.mysqlSchemaPrint(ctx, run.name, name, password)
	if err != nil {
		return err
	}
	if diff := firstDifference(src.schema, schema); diff != "" {
		return fmt.Errorf("schema differs after restore: %s", diff)
	}
	if err := r.Runtime.Stop(ctx, id, r.wait()); err != nil {
		return fmt.Errorf("stop version %s cleanly: %w", run.to, err)
	}
	return nil
}

// startMySQLHelper runs a private server on volume. The event scheduler stays off, or the
// schema's own events would change rows between the count and the dump. The id is returned
// with an error too, so the caller can remove it.
func (r *MajorUpgradeRunner) startMySQLHelper(ctx context.Context, run *upgradeRun, name, version, volume, password string, args []string) (string, error) {
	prefix := "MYSQL"
	if run.engine == store.EngineMariaDB {
		prefix = "MARIADB"
	}
	id, err := r.Runtime.Create(ctx, docker.ContainerSpec{
		Name: name, Image: database.ImageRef(run.engine, version),
		Env: map[string]string{
			prefix + "_ROOT_PASSWORD": password, prefix + "_DATABASE": run.name,
			prefix + "_USER": run.name, prefix + "_PASSWORD": password,
		},
		Command: append([]string{"--event-scheduler=OFF"}, args...),
		Volumes: []docker.VolumeMount{{Name: volume, ContainerPath: mysqlDataMount}},
	})
	if err != nil {
		return "", fmt.Errorf("create container %q: %w", name, err)
	}
	if err := r.Runtime.Start(ctx, id); err != nil {
		return id, fmt.Errorf("start container %q: %w", name, err)
	}
	return id, r.waitMySQL(ctx, run.engine, name, password)
}

func (r *MajorUpgradeRunner) dropHelper(ctx context.Context, id string) {
	if err := r.Runtime.Stop(ctx, id, r.wait()); err != nil {
		r.log().Warn("backup: major upgrade: stop helper container failed", slog.String("container_id", id), slog.String("error", err.Error()))
	}
	if err := r.Runtime.Remove(ctx, id, true); err != nil {
		r.log().Warn("backup: major upgrade: helper container left behind", slog.String("container_id", id), slog.String("error", err.Error()))
	}
}

// removeHelpers clears helper containers a crash or a failed cleanup left on the volumes. A
// server still writing to the data volume would corrupt a rollback, so failing here stops it.
func (r *MajorUpgradeRunner) removeHelpers(ctx context.Context, run *upgradeRun) error {
	for _, pattern := range []string{upgradeSourceNamePattern, upgradeTargetNamePattern} {
		name := fmt.Sprintf(pattern, run.name, shortID(run.id))
		state, err := r.Runtime.InspectByName(ctx, name)
		if err != nil {
			return fmt.Errorf("inspect helper container %q: %w", name, err)
		}
		if state == nil {
			continue
		}
		if state.Running {
			if err := r.Runtime.Stop(ctx, state.ID, r.wait()); err != nil {
				return fmt.Errorf("stop helper container %q: %w", name, err)
			}
		}
		if err := r.Runtime.Remove(ctx, state.ID, true); err != nil {
			return fmt.Errorf("remove helper container %q: %w", name, err)
		}
	}
	return nil
}

var errSnapshotEmpty = errors.New("the snapshot is empty, the live data was left alone")

// checkSnapshotHasFiles guards the wipe: Docker silently creates a missing volume, empty.
func (r *MajorUpgradeRunner) checkSnapshotHasFiles(ctx context.Context, run *upgradeRun) error {
	ok, err := VolumeHasFiles(ctx, r.Runtime, run.snapshot)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("snapshot volume %q: %w", run.snapshot, errSnapshotEmpty)
	}
	return nil
}

// checkSnapshotLogin boots the snapshot and logs in with the current password, because a
// rotation since the upgrade would leave the rolled back server unreachable.
func (r *MajorUpgradeRunner) checkSnapshotLogin(ctx context.Context, run *upgradeRun) error {
	password, err := r.password(ctx, run.engine, run.name)
	if err != nil {
		return err
	}
	if err := r.removeHelpers(ctx, run); err != nil {
		return err
	}
	if err := r.checkSnapshotHasFiles(ctx, run); err != nil {
		return err
	}
	name := fmt.Sprintf(upgradeSourceNamePattern, run.name, shortID(run.id))
	id, err := r.startMySQLHelper(ctx, run, name, run.from, run.snapshot, password, nil)
	if id != "" {
		defer func() { r.dropHelper(context.WithoutCancel(ctx), id) }()
	}
	if err != nil {
		return fmt.Errorf("the snapshot does not accept the current password (was it rotated since the upgrade?), nothing was changed: %w", err)
	}
	return nil
}

func (r *MajorUpgradeRunner) password(ctx context.Context, engine, name string) (string, error) {
	key, ok := database.PasswordSecretKey(engine)
	if !ok || r.Secrets == nil {
		return "", fmt.Errorf("no stored password is available for %s database %q", engine, name)
	}
	password, err := r.Secrets.Resolve(ctx, name, key)
	if err != nil {
		return "", fmt.Errorf("resolve the password of database %q: %w", name, err)
	}
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return "", fmt.Errorf("the stored password of database %q is empty or malformed", name)
	}
	return password, nil
}

func (r *MajorUpgradeRunner) mysqlSQL(ctx context.Context, container, password, sql string) (string, error) {
	rc, err := r.Runtime.ExecWithInput(ctx, container, []string{"sh", "-c", mysqlStdinScript}, strings.NewReader(password+"\n"+sql+"\n"))
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	return strings.TrimSpace(string(b)), err
}

func (r *MajorUpgradeRunner) mysqlVersion(ctx context.Context, container, password string) (string, error) {
	out, err := r.mysqlSQL(ctx, container, password, "SELECT VERSION();")
	if err != nil {
		return "", fmt.Errorf("read server version: %w", err)
	}
	if _, ok := database.ParseSeries(out); !ok {
		return "", fmt.Errorf("server reports an unreadable version %q", out)
	}
	return out, nil
}

func (r *MajorUpgradeRunner) checkMySQLSeries(ctx context.Context, container, password, want string) error {
	var got string
	if err := r.retry(ctx, func() (err error) { got, err = r.mysqlVersion(ctx, container, password); return err }); err != nil {
		return err
	}
	g, _ := database.ParseSeries(got)
	w, _ := database.ParseSeries(want)
	if g.Major != w.Major || (w.HasMinor && g.Minor != w.Minor) {
		return fmt.Errorf("server reports version %q, expected series %s", got, w)
	}
	return nil
}

// waitMySQL needs a TCP answer first: the image's init server listens on the socket only.
func (r *MajorUpgradeRunner) waitMySQL(ctx context.Context, engine, container, password string) error {
	deadline := time.Now().Add(r.wait())
	for {
		_, err := execOutput(ctx, r.Runtime, container, readyCmds[engine])
		if err == nil {
			if _, err = r.mysqlVersion(ctx, container, password); err == nil {
				return nil
			}
			// A wrong password does not get better by waiting.
			if strings.Contains(err.Error(), "Access denied") {
				return err
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%q does not accept connections: %w", container, err)
		}
		if err := sleepCtx(ctx, r.poll()); err != nil {
			return err
		}
	}
}

// mysqlBlockers lists server state a single schema dump leaves behind.
func (r *MajorUpgradeRunner) mysqlBlockers(ctx context.Context, engine, name, container, password string) ([]string, error) {
	found, err := LogicalMoveBlockers(ctx, r.Runtime, engine, container)
	if err != nil {
		return nil, err
	}
	out, err := r.mysqlSQL(ctx, container, password, mysqlBlockersSQL(engine, name))
	if err != nil {
		return nil, fmt.Errorf("inspect logins and server settings of %q: %w", container, err)
	}
	return append(found, nonEmptyLines(out)...), nil
}

func mysqlBlockersSQL(engine, name string) string {
	lit := mysqlLiteral(name)
	grantee := "CONCAT(CHAR(39), " + lit + ", CHAR(39), '@', CHAR(39), '%', CHAR(39))"
	// The image escapes underscores in the granted schema name.
	schema := "REPLACE(table_schema, CONCAT(CHAR(92), '_'), '_')"
	queries := []string{
		"SELECT CONCAT('owner login from host ', host) FROM mysql.user WHERE user = " + lit + " AND host <> '%'",
		"SELECT CONCAT('server wide privilege ', privilege_type, ' of the owner login') FROM information_schema.user_privileges WHERE grantee = " + grantee + " AND privilege_type <> 'USAGE'",
		"SELECT DISTINCT CONCAT('owner privileges on schema ', table_schema) FROM information_schema.schema_privileges WHERE grantee = " + grantee + " AND (" + schema + " <> " + lit + " OR is_grantable = 'YES')",
		"SELECT DISTINCT CONCAT('owner privileges on table ', table_schema, '.', table_name) FROM information_schema.table_privileges WHERE grantee = " + grantee + " AND table_schema <> " + lit,
		fmt.Sprintf("SELECT 'reduced privileges of the owner login' FROM (SELECT COUNT(*) AS n FROM information_schema.schema_privileges WHERE grantee = %s AND %s = %s) g WHERE g.n < %d", grantee, schema, lit, mysqlAllSchemaPrivileges),
		"SELECT CONCAT('loadable function ', name) FROM mysql.func",
		"SELECT CONCAT('installed plugin ', name) FROM mysql.plugin",
		"SELECT CONCAT('federated server ', server_name) FROM mysql.servers",
		"SELECT CONCAT('table ', table_name, ' of type ', table_type) FROM information_schema.tables WHERE table_schema = " + lit + " AND table_type NOT IN ('BASE TABLE', 'VIEW', 'SEQUENCE')",
		// Dumps print FLOAT with six digits, so stored values change. DOUBLE holds every FLOAT exactly.
		"SELECT CONCAT('FLOAT column ', c.table_name, '.', c.column_name, ' (the dump rounds it, change it to DOUBLE)') FROM information_schema.columns c JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name WHERE c.table_schema = " + lit + " AND c.data_type = 'float' AND t.table_type <> 'VIEW'",
	}
	if engine == store.EngineMySQL {
		queries = append(queries,
			"SELECT CONCAT('SET PERSIST setting ', variable_name) FROM performance_schema.persisted_variables",
			"SELECT CONCAT('sign-in plugin ', plugin, ' of the owner login') FROM mysql.user WHERE user = "+lit+" AND plugin <> 'caching_sha2_password'")
	}
	return strings.Join(queries, ";\n") + ";"
}

// mysqlSchemaPrint describes the schema's objects in a form that is equal on both versions.
func (r *MajorUpgradeRunner) mysqlSchemaPrint(ctx context.Context, name, container, password string) (string, error) {
	lit := mysqlLiteral(name)
	out, err := r.mysqlSQL(ctx, container, password, strings.Join([]string{
		"SELECT CONCAT('schema default ', default_character_set_name, ' ', default_collation_name) FROM information_schema.schemata WHERE schema_name = " + lit,
		"SELECT CONCAT('table ', table_name, ' ', table_type, ' ', COALESCE(engine, '-'), ' ', COALESCE(table_collation, '-')) FROM information_schema.tables WHERE table_schema = " + lit + " AND table_type <> 'VIEW'",
		"SELECT CONCAT('view ', table_name) FROM information_schema.views WHERE table_schema = " + lit,
		"SELECT CONCAT('columns of ', table_name, ' ', COUNT(*)) FROM information_schema.columns WHERE table_schema = " + lit + " GROUP BY table_name",
		"SELECT CONCAT('column ', c.table_name, ' ', c.ordinal_position, ' ', c.column_name, ' ', c.column_type, ' ', COALESCE(c.character_set_name, '-'), ' ', COALESCE(c.collation_name, '-'), ' ') FROM information_schema.columns c JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name WHERE c.table_schema = " + lit + " AND t.table_type <> 'VIEW'",
		"SELECT CONCAT('indexes of ', table_name, ' ', COUNT(*)) FROM information_schema.statistics WHERE table_schema = " + lit + " GROUP BY table_name",
		"SELECT CONCAT('constraints of ', table_name, ' ', COUNT(*)) FROM information_schema.table_constraints WHERE table_schema = " + lit + " GROUP BY table_name",
		"SELECT CONCAT('routine ', routine_type, ' ', routine_name) FROM information_schema.routines WHERE routine_schema = " + lit,
		"SELECT CONCAT('trigger ', trigger_name, ' on ', event_object_table) FROM information_schema.triggers WHERE trigger_schema = " + lit,
		"SELECT CONCAT('event ', event_name) FROM information_schema.events WHERE event_schema = " + lit,
	}, ";\n")+";")
	if err != nil {
		return "", fmt.Errorf("describe the schema in %q: %w", container, err)
	}
	return normalizeSchemaPrint(out), nil
}

// normalizeSchemaPrint evens out spelling that differs between versions: utf8 for utf8mb3 and
// integer display widths. Sorted here because server collations order names differently.
func normalizeSchemaPrint(out string) string {
	out = utf8AliasPattern.ReplaceAllString(out, "utf8mb3_")
	out = strings.ReplaceAll(out, " utf8 ", " utf8mb3 ")
	lines := nonEmptyLines(intWidthPattern.ReplaceAllString(out, "$1"))
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// releaseNumber drops the build suffix: MariaDB adds "-log" when a log is on, which the helper runs without.
func releaseNumber(version string) string {
	number, _, _ := strings.Cut(version, "-")
	return number
}

func firstDifference(before, after string) string {
	want, got := nonEmptyLines(before), nonEmptyLines(after)
	for i := 0; i < len(want) || i < len(got); i++ {
		w, g := "nothing", "nothing"
		if i < len(want) {
			w = want[i]
		}
		if i < len(got) {
			g = got[i]
		}
		if w != g {
			return fmt.Sprintf("before %q, after %q", w, g)
		}
	}
	return ""
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func mysqlLiteral(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(s) + "'"
}

// mysqlDumpIsComplete wants the completion line last, so row text that quotes it cannot pass.
func mysqlDumpIsComplete(f *os.File) error {
	tail, err := readTail(f, 512)
	if err != nil {
		return err
	}
	last := strings.TrimSpace(string(tail))
	if i := strings.LastIndexByte(last, '\n'); i >= 0 {
		last = last[i+1:]
	}
	if !strings.HasPrefix(last, mysqlDumpCompletePrefix) {
		return errors.New("dump of the old server is truncated: missing the completion line")
	}
	return nil
}
