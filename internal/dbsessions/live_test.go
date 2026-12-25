package dbsessions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
)

const (
	liveWait = 30 * time.Second
	// liveMaxClients keeps the connection test off servers where filling every slot is not cheap.
	liveMaxClients = 60
)

type cliExec struct{}

func (cliExec) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	c := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", id}, cmd...)...) //nolint:gosec // test-only, the container comes from the operator's environment
	c.Stdin = stdin
	out, err := c.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = &docker.ExecExitError{Container: id, ExitCode: exit.ExitCode(), Stderr: string(exit.Stderr)}
	}
	return io.NopCloser(io.MultiReader(strings.NewReader(string(out)), endWith{err})), nil
}

// liveDB is one throwaway database inside the operator's test container.
type liveDB struct {
	t      *testing.T
	target dbviewer.Target
	name   string
	// client opens a shell command that reads SQL from stdin; $1 is the database.
	client string
}

func (l liveDB) options() Options {
	return Options{Timeout: 10 * time.Second, MaxSessions: 100, StatementChars: 200}
}

// The client connects by network address, since a local MySQL login counts as Levelrail's own.
const mysqlLiveClient = `read -r H < /proc/sys/kernel/hostname; BIN=$(command -v mysql || command -v mariadb); MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}" exec "$BIN" -h"$H" -uroot --default-character-set=utf8mb4 --force "$1"`

const postgresLiveClient = `PGAPPNAME=lr-test exec psql -X -q -U "$POSTGRES_USER" -d "$1"`

// newLiveDB creates its own database and drops only that one.
func newLiveDB(t *testing.T, envKey string, d dbviewer.Dialect) liveDB {
	t.Helper()
	id := os.Getenv(envKey)
	if testing.Short() || id == "" {
		t.Skipf("live test, set %s to a container name", envKey)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	l := liveDB{t: t, name: "lr_sessions_" + hex.EncodeToString(suffix), client: mysqlLiveClient,
		target: dbviewer.Target{Exec: cliExec{}, ContainerID: id, Dialect: d}}
	admin, drop := "mysql", "DROP DATABASE "+l.name+";\n"
	if d == dbviewer.DialectPostgres {
		l.client, admin, drop = postgresLiveClient, "postgres", "DROP DATABASE "+l.name+" WITH (FORCE);\n"
	}
	l.sql(admin, "CREATE DATABASE "+l.name+";\n")
	t.Cleanup(func() { l.sql(admin, drop) })
	l.sql(l.name, "CREATE TABLE lr_lock (id int primary key, n int);\nINSERT INTO lr_lock VALUES (1, 0);\n")
	return l
}

func (l liveDB) sql(database, script string) {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveWait)
	defer cancel()
	c := exec.CommandContext(ctx, "docker", "exec", "-i", l.target.ContainerID, "sh", "-c", l.client, "sh", database) //nolint:gosec // test-only
	c.Stdin = strings.NewReader(script)
	if out, err := c.CombinedOutput(); err != nil {
		l.t.Fatalf("%s: %v %s", script, err, out)
	}
}

// open starts a client that runs script and stays connected until the test ends.
func (l liveDB) open(client, script string) {
	l.t.Helper()
	rc, stdin := io.Pipe()
	c := exec.Command("docker", "exec", "-i", l.target.ContainerID, "sh", "-c", client, "sh", l.name) //nolint:gosec // test-only
	c.Stdin = rc
	if err := c.Start(); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() {
		_ = stdin.Close()
		stop := time.AfterFunc(liveWait, func() { _ = c.Process.Kill() })
		defer stop.Stop()
		_ = c.Wait()
	})
	if _, err := io.WriteString(stdin, script); err != nil {
		l.t.Fatal(err)
	}
}

// until reads sessions of this test's database until ok accepts them.
func (l liveDB) until(what string, ok func(Snapshot) bool) Snapshot {
	l.t.Helper()
	var last Snapshot
	for deadline := time.Now().Add(liveWait); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		snap, err := List(context.Background(), l.target, l.options())
		if err != nil {
			l.t.Fatal(err)
		}
		own := []Session{}
		for _, s := range snap.Sessions {
			if s.Database == l.name {
				own = append(own, s)
			}
		}
		snap.Sessions = own
		if last = snap; ok(snap) {
			return snap
		}
	}
	l.t.Fatalf("%s: never seen, last reading %+v", what, last)
	return last
}

func hasChain(s Snapshot) bool { return len(Tree(s.Sessions)) == 1 }

func (l liveDB) root(snap Snapshot) Session {
	l.t.Helper()
	d := Diagnose(snap, Thresholds{IdleTransaction: time.Hour, ConnectionPercent: 100})
	if d.Status != StatusBlocked || d.Root == nil {
		l.t.Fatalf("diagnosis = %+v", d)
	}
	return *d.Root
}

func (l liveDB) act(action string, s Session) error {
	_, err := Act(context.Background(), l.target, l.options(), action, Ref{ID: s.ID, Started: s.Started, Statement: s.StatementID})
	return err
}

// liveBlocking cancels the statement of a busy blocker, then ends it, and expects the waiter to get through.
func liveBlocking(t *testing.T, l liveDB, hold, sleep, wait string) {
	l.open(l.client, hold+sleep)
	l.until("busy blocker", func(s Snapshot) bool {
		return len(s.Sessions) == 1 && s.Sessions[0].State == "active" && strings.Contains(strings.ToLower(s.Sessions[0].Statement), "sleep")
	})
	l.open(l.client, wait)
	root := l.root(l.until("blocking chain", hasChain))

	stale := root
	stale.StatementID = "2020-01-01T00:00:00Z"
	if err := l.act(ActionCancel, stale); !errors.Is(err, ErrStatementChanged) {
		t.Fatalf("cancel of another statement = %v", err)
	}
	if err := l.act(ActionCancel, root); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	l.until("cancelled statement", func(s Snapshot) bool {
		for _, x := range s.Sessions {
			if x.ID == root.ID {
				return x.State != "active"
			}
		}
		return false
	})
	if err := l.act(ActionEnd, root); err != nil {
		t.Fatalf("end: %v", err)
	}
	l.until("released waiter", func(s Snapshot) bool {
		for _, x := range s.Sessions {
			if x.ID == root.ID || len(x.BlockedBy) > 0 {
				return false
			}
		}
		return true
	})
	if err := l.act(ActionEnd, root); !errors.Is(err, ErrGone) {
		t.Fatalf("end of an ended session = %v", err)
	}
}

// liveCancelNonASCII proves that the server hashes the statement to the same value as Levelrail does.
func liveCancelNonASCII(t *testing.T, l liveDB) {
	l.open(l.client, "SELECT SLEEP(60) AS 'Größe 日本語';\n")
	busy := l.until("busy session", func(s Snapshot) bool {
		return len(s.Sessions) == 1 && s.Sessions[0].State == "active" && strings.Contains(strings.ToLower(s.Sessions[0].Statement), "sleep")
	}).Sessions[0]
	if err := l.act(ActionCancel, busy); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	l.until("cancelled statement", func(s Snapshot) bool { return len(s.Sessions) == 1 && s.Sessions[0].State != "active" })
}

// liveConnectionsFull takes every connection for a short time and expects the coded refusal.
func liveConnectionsFull(t *testing.T, l liveDB) {
	snap := l.until("a first reading", func(Snapshot) bool { return true })
	if snap.MaxConnections > liveMaxClients {
		t.Skipf("max_connections is %d, start the container with %d or less", snap.MaxConnections, liveMaxClients)
	}
	// A refused client tries again, else a reading that held the last slot would leave it free.
	fill := fmt.Sprintf(`i=0; while [ $i -lt %d ]; do (sleep 20 | (until sh -c "$2" sh "$1"; do sleep 0.2; done)) >/dev/null 2>&1 & i=$((i+1)); done; wait`, snap.MaxConnections+5)
	c := exec.Command("docker", "exec", l.target.ContainerID, "sh", "-c", fill, "sh", l.name, l.client) //nolint:gosec // test-only
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	// The clients leave on their own, and the cleanup needs a free connection.
	defer func() { _ = c.Wait() }()
	var err error
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if _, err = List(context.Background(), l.target, l.options()); errors.Is(err, ErrConnectionsExhausted) {
			return
		}
	}
	t.Fatalf("the connections never ran out, last error %v", err)
}

func TestLivePostgres(t *testing.T) {
	const env, d = "LR_SESSIONS_TEST_POSTGRES", dbviewer.DialectPostgres
	const hold = "BEGIN;\nLOCK TABLE lr_lock;\n"
	t.Run("blocking", func(t *testing.T) {
		liveBlocking(t, newLiveDB(t, env, d), hold, "SELECT pg_sleep(60);\n", "SELECT * FROM lr_lock;\n")
	})
	t.Run("table restore is refused", func(t *testing.T) {
		l := newLiveDB(t, env, d)
		l.open(l.client, "SET application_name = '"+TableRestorePrefix+"live';\n"+hold)
		// The reader must come second, else it finishes before the lock exists.
		l.until("table lock", func(s Snapshot) bool {
			return slices.ContainsFunc(s.Sessions, func(x Session) bool { return strings.HasPrefix(x.Statement, "LOCK TABLE") && x.State != "active" })
		})
		l.open(l.client, "SELECT * FROM lr_lock;\n")
		root := l.root(l.until("blocking chain", hasChain))
		for _, action := range []string{ActionCancel, ActionEnd} {
			if err := l.act(action, root); root.Protected != ProtectedBackup || !errors.Is(err, ErrProtected) {
				t.Fatalf("%s: protected = %q err = %v", action, root.Protected, err)
			}
		}
	})
	t.Run("connections full", func(t *testing.T) { liveConnectionsFull(t, newLiveDB(t, env, d)) })
}

const (
	mysqlLiveHold  = "BEGIN;\nUPDATE lr_lock SET n = n + 1 WHERE id = 1;\n"
	mysqlLiveSleep = "SELECT SLEEP(60);\n"
	mysqlLiveWait  = "UPDATE lr_lock SET n = 0 WHERE id = 1;\n"
	mysqlLiveRead  = "BEGIN;\nSELECT * FROM lr_lock;\n"
	mysqlLiveAlter = "ALTER TABLE lr_lock ADD COLUMN extra int;\n"
)

func TestLiveMySQL(t *testing.T) {
	const env, d = "LR_SESSIONS_TEST_MYSQL", dbviewer.DialectMySQL
	t.Run("blocking", func(t *testing.T) {
		liveBlocking(t, newLiveDB(t, env, d), mysqlLiveHold, mysqlLiveSleep, mysqlLiveWait)
	})
	t.Run("non-ASCII statement", func(t *testing.T) { liveCancelNonASCII(t, newLiveDB(t, env, d)) })
	t.Run("metadata lock", func(t *testing.T) {
		liveBlocking(t, newLiveDB(t, env, d), mysqlLiveRead, mysqlLiveSleep, mysqlLiveAlter)
	})
	t.Run("connections full", func(t *testing.T) { liveConnectionsFull(t, newLiveDB(t, env, d)) })
}

func TestLiveMariaDB(t *testing.T) {
	const env, d = "LR_SESSIONS_TEST_MARIADB", dbviewer.DialectMariaDB
	t.Run("blocking", func(t *testing.T) {
		liveBlocking(t, newLiveDB(t, env, d), mysqlLiveHold, mysqlLiveSleep, mysqlLiveWait)
	})
	t.Run("non-ASCII statement", func(t *testing.T) { liveCancelNonASCII(t, newLiveDB(t, env, d)) })
	t.Run("metadata lock is unknown", func(t *testing.T) {
		l := newLiveDB(t, env, d)
		l.open(l.client, mysqlLiveRead)
		l.until("reader", func(s Snapshot) bool { return len(s.Sessions) == 1 && s.Sessions[0].State == "idle in transaction" })
		l.open(l.client, mysqlLiveAlter)
		snap := l.until("metadata wait", func(s Snapshot) bool {
			for _, x := range s.Sessions {
				if x.lockWithoutHolder() {
					return true
				}
			}
			return false
		})
		if diag := Diagnose(snap, Thresholds{IdleTransaction: time.Hour, ConnectionPercent: 100}); diag.Status != StatusUnknown {
			t.Fatalf("diagnosis = %+v", diag)
		}
	})
	t.Run("connections full", func(t *testing.T) { liveConnectionsFull(t, newLiveDB(t, env, d)) })
}
