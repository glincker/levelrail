package dbaccess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ErrHealthUnsupported means no connection or disk probe exists for the engine.
var ErrHealthUnsupported = fmt.Errorf("database health probe not supported for this engine")

// Scripts run inside the database container and read the root credentials from its own environment, so no secret crosses the exec argv.
func connectionsScript(engine string) (string, bool) {
	switch engine {
	case store.EnginePostgres:
		return `exec psql -X -At -F ' ' --no-password -U "$POSTGRES_USER" "$POSTGRES_USER" ` +
			`-c "SELECT count(*), current_setting('max_connections') FROM pg_stat_activity"`, true
	case store.EngineMySQL:
		return mysqlConnectionsScript("mysql", "MYSQL_ROOT_PASSWORD"), true
	case store.EngineMariaDB:
		return mysqlConnectionsScript("mariadb", "MARIADB_ROOT_PASSWORD"), true
	case store.EngineRedis, store.EngineValkey, store.EngineKeyDB:
		// KeyDB ships keydb-cli, not redis-cli.
		return `B=$(command -v redis-cli || command -v keydb-cli) || exit 1; RC="$B"; $RC ping >/dev/null 2>&1 || RC="$B --tls --insecure -p 6380"; ` +
			`u=$($RC INFO clients | tr -d '\r' | awk -F: '/^connected_clients/{print $2}'); ` +
			`m=$($RC CONFIG GET maxclients | tail -1 | tr -d '\r'); echo "$u $m"`, true
	case store.EngineDragonfly:
		// A password or TLS needs redis-cli (REDISCLI_AUTH carries the password); plain uses bash /dev/tcp.
		return `if [ -n "$REDISCLI_AUTH" ] || [ -f /certs/tls.crt ]; then RC="redis-cli"; [ -f /certs/tls.crt ] && RC="redis-cli --tls --cacert /certs/tls.crt"; ` +
			`u=$($RC INFO clients | tr -d '\r' | awk -F: '/^connected_clients/{print $2}'); m=$($RC CONFIG GET maxclients | tail -1 | tr -d '\r'); echo "$u $m"; else ` +
			dragonflyConnectionsScript + `; fi`, true
	}
	return "", false
}

// The maxclients value is the second line after its name in the RESP array reply.
const dragonflyConnectionsScript = `out=$(bash -c 'exec 3<>/dev/tcp/127.0.0.1/6379 || exit 1; printf "INFO clients\r\nCONFIG GET maxclients\r\nQUIT\r\n" >&3; cat <&3') || exit 1; ` +
	`printf '%s\n' "$out" | tr -d '\r' | awk -F: '/^connected_clients:/{u=$2} $0=="maxclients"{f=2;next} f>0{f--; if(f==0)m=$0} END{print u, m}'`

func mysqlConnectionsScript(bin, passEnv string) string {
	return `export MYSQL_PWD="$` + passEnv + `"; ` +
		`u=$(` + bin + ` -N -B -uroot -e "SHOW GLOBAL STATUS LIKE 'Threads_connected'" 2>/dev/null | awk '{print $2}'); ` +
		`m=$(` + bin + ` -N -B -uroot -e "SELECT @@max_connections" 2>/dev/null); echo "$u $m"`
}

func dataPath(engine string) (string, bool) {
	switch engine {
	case store.EnginePostgres:
		return "/var/lib/postgresql/data", true
	case store.EngineMySQL, store.EngineMariaDB:
		return "/var/lib/mysql", true
	case store.EngineMongoDB:
		return "/data/db", true
	case store.EngineDocumentDB:
		return "/data", true
	case store.EngineDynamoDB:
		return "/home/dynamodblocal/data", true
	case store.EngineNATS:
		return "/data", true
	case store.EngineRabbitMQ:
		return "/var/lib/rabbitmq", true
	}
	if store.IsRedisFamily(engine) {
		return "/data", true
	}
	return "", false
}

func runHealthScript(ctx context.Context, ex Exec, containerID, script string) (string, error) {
	return runHealthScriptInput(ctx, ex, containerID, script, "")
}

func runHealthScriptInput(ctx context.Context, ex Exec, containerID, script, stdin string) (string, error) {
	rc, err := ex.ExecWithInput(ctx, containerID, []string{"sh", "-c", script}, strings.NewReader(stdin))
	if err != nil {
		return "", wrapExec(err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, 4096))
	if err != nil {
		return "", fmt.Errorf("read health probe output: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ReadConnections returns connections in use and the server limit for a running database container.
func ReadConnections(ctx context.Context, ex Exec, containerID, engine string) (used, limit int, err error) {
	script, ok := connectionsScript(engine)
	if !ok {
		return 0, 0, ErrHealthUnsupported
	}
	out, err := runHealthScript(ctx, ex, containerID, script)
	if err != nil {
		return 0, 0, err
	}
	return parseTwoInts(out)
}

// ReadDiskUsedPercent returns how full the filesystem under the database's data directory is.
func ReadDiskUsedPercent(ctx context.Context, ex Exec, containerID, engine string) (float64, error) {
	path, ok := dataPath(engine)
	if !ok {
		return 0, ErrHealthUnsupported
	}
	out, err := runHealthScript(ctx, ex, containerID, `df -P "`+path+`" | awk 'NR==2{gsub("%","",$5);print $5}'`)
	if err != nil {
		return 0, err
	}
	v, perr := strconv.ParseFloat(out, 64)
	if perr != nil {
		return 0, fmt.Errorf("parse disk usage %q: %w", out, perr)
	}
	return v, nil
}

// ReadDiskBytes returns used and total bytes of the filesystem under the database's data directory.
func ReadDiskBytes(ctx context.Context, ex Exec, containerID, engine string) (used, total int64, err error) {
	path, ok := dataPath(engine)
	if !ok {
		return 0, 0, ErrHealthUnsupported
	}
	out, err := runHealthScript(ctx, ex, containerID, `df -Pk "`+path+`" | awk 'NR==2{print $3*1024, $2*1024}'`)
	if err != nil {
		return 0, 0, err
	}
	u, t, perr := parseTwoInts(out)
	if perr != nil {
		return 0, 0, perr
	}
	return int64(u), int64(t), nil
}

func parseTwoInts(out string) (int, int, error) {
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("unexpected connection probe output %q", out)
	}
	a, errA := strconv.Atoi(fields[0])
	b, errB := strconv.Atoi(fields[1])
	if errA != nil || errB != nil {
		return 0, 0, fmt.Errorf("unexpected connection probe output %q", out)
	}
	return a, b, nil
}

// ErrPoolerStatsUnavailable means the pooler admin console refused the stored owner password, for example while a rotation is still reaching the pooler.
var ErrPoolerStatsUnavailable = errors.New("pooler stats unavailable")

// ReadPoolerPools returns raw pgbouncer SHOW POOLS output, read through the database container's psql so no pooler image tooling is needed.
// The current stored owner password goes in on stdin, never argv and never the container env, which goes stale after a rotation.
func ReadPoolerPools(ctx context.Context, ex Exec, containerID string, port int, password string) (string, error) {
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return "", ErrPoolerStatsUnavailable
	}
	rc, err := ex.ExecWithInput(ctx, containerID, []string{"sh", "-c", `IFS= read -r PGPASSWORD; export PGPASSWORD; exec psql -X -A -F '|' --no-password -h 127.0.0.1 -p ` +
		strconv.Itoa(port) + ` -U "$POSTGRES_USER" pgbouncer -c 'SHOW POOLS'`}, strings.NewReader(password+"\n"))
	if err != nil {
		// psql exits 2 when the server refuses the login, which is how a stale password shows.
		var ee *docker.ExecExitError
		if errors.As(err, &ee) && ee.ExitCode == 2 {
			return "", ErrPoolerStatsUnavailable
		}
		return "", wrapExec(err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, 4096))
	if err != nil {
		return "", fmt.Errorf("read health probe output: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
