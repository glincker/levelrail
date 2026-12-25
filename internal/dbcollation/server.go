package dbcollation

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

	"github.com/glincker/levelrail/internal/docker"
)

const (
	checkApp = "levelrail-check"
	// rebuildAppPrefix marks the sessions of a rebuild, so one left by an earlier process is recognised.
	rebuildAppPrefix = "levelrail-rebuild-"
	// MinMajor is the first release that can rebuild an index without blocking writes.
	MinMajor = 12
)

// Exec runs a command with stdin in a database container; docker.Runtime satisfies it.
type Exec interface {
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
}

// Server is one running Postgres container and its admin login.
type Server struct {
	exec      Exec
	container string
	user      string
	readLimit time.Duration
}

// SQLError is a refused statement. It carries the SQLSTATE only: Postgres puts row values in its message.
type SQLError struct{ Code string }

func (e *SQLError) Error() string {
	// ref: 17d58e58c915
	if e.Code == "" {
		return "the database refused the statement"
	}
	return "the database refused the statement with code " + e.Code
}

// Open reads the admin login from the container. readLimit bounds each reading inside Postgres, because
// ending the exec does not end the statement.
func Open(ctx context.Context, exec Exec, container string, readLimit time.Duration) (Server, error) {
	s := Server{exec: exec, container: container, readLimit: readLimit}
	out, err := s.command(ctx, readLimit, []string{"printenv", "POSTGRES_USER"}, "")
	if err != nil {
		return Server{}, fmt.Errorf("read the database login: %w", err)
	}
	if s.user = strings.TrimRight(out, "\r\n"); s.user == "" {
		return Server{}, errors.New("read the database login: the container has none")
	}
	return s, nil
}

// command ends at limit plus one reading, so a container runtime that hangs never holds the database for ever.
func (s Server) command(ctx context.Context, limit time.Duration, cmd []string, stdin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit+s.readLimit)
	defer cancel()
	rc, err := s.exec.ExecWithInput(ctx, s.container, cmd, strings.NewReader(stdin))
	if err != nil {
		return "", sqlError(err)
	}
	defer func() { _ = rc.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = rc.Close() })
	defer stop()
	out, err := io.ReadAll(rc)
	if ctx.Err() != nil {
		return "", fmt.Errorf("run a command in the database container: %w", ctx.Err())
	}
	if err != nil {
		return "", sqlError(err)
	}
	return string(out), nil
}

// Warnings carry a code too, and one about the library comes before most errors here.
var sqlStateRE = regexp.MustCompile(`(?m)\b(?:ERROR|FATAL|PANIC):\s+([0-9A-Z]{5})\s*$`)

func sqlError(err error) error {
	var ee *docker.ExecExitError
	if !errors.As(err, &ee) {
		return fmt.Errorf("run a command in the database container: %w", err)
	}
	if m := sqlStateRE.FindStringSubmatch(ee.Stderr); m != nil {
		return &SQLError{Code: m[1]}
	}
	return &SQLError{}
}

// psql starts without a shell. The database name is a quoted connection value, because psql reads a bare
// name that contains "=" as connection settings. Only pg_catalog is on the search path, so an object a
// database user made is never picked up by these admin sessions.
func (s Server) psql(database, app string) []string {
	conn := "dbname=" + connValue(database) + " user=" + connValue(s.user) + " application_name=" + connValue(app) +
		" client_encoding=UTF8 connect_timeout=10 options='-c search_path=pg_catalog -c statement_timeout=" + seconds(s.readLimit) + "'"
	return []string{"psql", "-X", "-q", "-A", "-t", "--no-password", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=sqlstate", "-d", conn}
}

func connValue(v string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'"
}

func seconds(d time.Duration) string { return strconv.FormatInt(int64(d/time.Second), 10) + "s" }

func (s Server) run(ctx context.Context, database, app string, limit time.Duration, script string) (string, error) {
	return s.command(ctx, limit, s.psql(database, app), script)
}

func readJSON[T any](ctx context.Context, s Server, database, script string) (T, error) {
	var v T
	out, err := s.run(ctx, database, checkApp, s.readLimit, script)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return v, errors.New("the database gave an unexpected answer")
	}
	return v, nil
}

var freeCmd = []string{"sh", "-c", `d="${PGDATA:-/var/lib/postgresql/data}"; [ -d "$d" ] || d=/var/lib/postgresql; df -Pk "$d" | awk 'NR==2 {print $4}'`}

func (s Server) freeBytes(ctx context.Context) (int64, error) {
	out, err := s.command(ctx, s.readLimit, freeCmd, "")
	if err != nil {
		return 0, fmt.Errorf("read free disk space: %w", err)
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0, errors.New("read free disk space: unexpected answer")
	}
	return kb << 10, nil
}

// glibc is "" when the container has no such tool.
func (s Server) glibc(ctx context.Context) (string, error) {
	out, err := s.command(ctx, s.readLimit, []string{"getconf", "GNU_LIBC_VERSION"}, "")
	var refused *SQLError
	if err != nil && !errors.As(err, &refused) {
		return "", fmt.Errorf("read the system library: %w", err)
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "glibc "), nil
}
