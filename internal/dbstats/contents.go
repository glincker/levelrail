package dbstats

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
)

const maxOutsideOutput = 64 << 10

// outsideSQL lists what a dump of the main database leaves out. Every server also has an
// empty "postgres" database, so that one only counts once it holds something of its own.
const outsideSQL = `SELECT 'db', datname::text FROM pg_database WHERE NOT datistemplate AND datname NOT IN (current_user, 'postgres') ` +
	`UNION ALL SELECT 'objects', count(*)::text FROM (` +
	`SELECT c.oid FROM pg_class c WHERE c.oid >= 16384 AND c.relkind IN ('r','p','m','S','f','v') AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e') ` +
	`UNION ALL SELECT p.oid FROM pg_proc p WHERE p.oid >= 16384 AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e') ` +
	`UNION ALL SELECT oid FROM pg_largeobject_metadata) o WHERE current_user <> 'postgres' ` +
	`UNION ALL SELECT 'end', ''`

// OutsideMainDatabase names the logical databases of a Postgres server that hold data a dump of the main one misses.
func OutsideMainDatabase(ctx context.Context, ex dbaccess.Exec, containerID string, timeout time.Duration) ([]string, error) {
	// ref: 95d4e4084b78
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	script := strings.Replace(psqlCommand(int(timeout.Milliseconds()), outsideSQL), `"$POSTGRES_USER" -c`, `postgres -c`, 1)
	rc, err := ex.ExecWithInput(ctx, containerID, []string{"sh", "-c", script}, strings.NewReader(""))
	if err != nil {
		return nil, fmt.Errorf("list logical databases: %w", err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, maxOutsideOutput+1))
	if err != nil {
		return nil, fmt.Errorf("read logical databases: %w", err)
	}
	return parseOutside(string(out))
}

func parseOutside(out string) ([]string, error) {
	var names []string
	ended := false
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		switch {
		case !ok || ended:
			return nil, errors.New("unexpected list of logical databases")
		case key == "db":
			names = append(names, value)
		case key == "objects":
			n, err := strconv.Atoi(value)
			if err != nil {
				return nil, errors.New("unexpected object count")
			}
			if n > 0 {
				names = append(names, "postgres")
			}
		case key == "end":
			ended = true
		default:
			return nil, errors.New("unexpected list of logical databases")
		}
	}
	// Without the end marker the list may be cut, and a missing name would look safe.
	if !ended {
		return nil, errors.New("the list of logical databases is incomplete")
	}
	return names, nil
}
