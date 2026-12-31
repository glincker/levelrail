package localenv

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/lazyre"
)

// DockerFunc runs one docker command with extra environment and an optional stdin, returning stdout.
type DockerFunc func(ctx context.Context, env []string, stdin io.Reader, args ...string) (string, error)

// PullRequest describes one dump to load into a new local container.
type PullRequest struct {
	Name    string
	Engine  string
	Version string
	// Dump is the raw dump; encrypted objects are refused.
	Dump io.ReadSeeker
	// Masking rules run before the URL is returned; a failure removes the container.
	Masking []dbmask.Rule
	// Port is the loopback port to publish; zero lets Docker pick one.
	Port         int
	ReadyTimeout time.Duration
	ReadyPoll    time.Duration
}

// PullResult is the running local copy.
type PullResult struct {
	Container string        `json:"container"`
	URL       string        `json:"url"`
	Masked    dbmask.Report `json:"masked,omitempty"`
}

type pullEngine struct {
	port     string
	scheme   string
	user     string
	database func(name string) string
	env      func(db, password string) []string
	ready    string
	load     string
}

const pullUser = "app"

var pullEngines = map[string]pullEngine{
	"postgres": {
		port: "5432", scheme: "postgres", user: pullUser,
		database: func(string) string { return pullUser },
		env: func(_, pw string) []string {
			return []string{"POSTGRES_USER=" + pullUser, "POSTGRES_PASSWORD=" + pw}
		},
		ready: `pg_isready -q -h 127.0.0.1 -U "$POSTGRES_USER"`,
		load:  `exec psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`,
	},
	"mysql": {
		port: "3306", scheme: "mysql", user: "root",
		database: localDBName,
		env: func(db, pw string) []string {
			return []string{"MYSQL_ROOT_PASSWORD=" + pw, "MYSQL_DATABASE=" + db}
		},
		ready: `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; mysqladmin ping --silent --protocol=tcp -h127.0.0.1 -uroot`,
		load:  `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysql -uroot "$MYSQL_DATABASE"`,
	},
	"mariadb": {
		port: "3306", scheme: "mysql", user: "root",
		database: localDBName,
		env: func(db, pw string) []string {
			return []string{"MARIADB_ROOT_PASSWORD=" + pw, "MARIADB_DATABASE=" + db}
		},
		ready: `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; mariadb-admin ping --silent --protocol=tcp -h127.0.0.1 -uroot`,
		load:  `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; exec mariadb -uroot "$MARIADB_DATABASE"`,
	},
}

var (
	pullNameRE    = lazyre.New(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)
	pullVersionRE = regexp.MustCompile(`^[0-9][0-9a-zA-Z.-]{0,31}$`)
	zstdMagic     = []byte{0x28, 0xb5, 0x2f, 0xfd}
	ageMagic      = []byte("age-encryption.org")
)

func localDBName(name string) string { return strings.ReplaceAll(name, "-", "_") }

// PullSupported reports whether a dump of engine can be loaded locally.
func PullSupported(engine string) bool {
	// ref: 5e06e66753ef
	_, ok := pullEngines[engine]
	return ok
}

// CheckPull refuses a request before any backup is taken or downloaded.
func CheckPull(name, engine, version string) error {
	if !PullSupported(engine) {
		return fmt.Errorf("pull supports postgres, mysql and mariadb, not %s", engine)
	}
	if !pullNameRE.MatchString(name) || !pullVersionRE.MatchString(version) {
		return fmt.Errorf("database %q has a name or version %q that cannot name a local image", name, version)
	}
	return nil
}

// Pull starts engine:version on a loopback port, loads the dump and optionally masks it.
// The container is removed on any failure.
func Pull(ctx context.Context, docker DockerFunc, r PullRequest) (res PullResult, err error) {
	if err := CheckPull(r.Name, r.Engine, r.Version); err != nil {
		return PullResult{}, err
	}
	if len(r.Masking) > 0 && !dbmask.Supported(r.Engine) {
		return PullResult{}, fmt.Errorf("masking is not available for %s", r.Engine)
	}
	if err := refuseEncrypted(r.Dump); err != nil {
		return PullResult{}, err
	}
	e := pullEngines[r.Engine]
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return PullResult{}, fmt.Errorf("generate a password: %w", err)
	}
	password, db := hex.EncodeToString(buf), e.database(r.Name)
	container := "levelrail-pull-" + r.Name + "-" + hex.EncodeToString(buf[:3])

	env := e.env(db, password)
	args := []string{"run", "--detach", "--name", container, "--label", "levelrail.pull=" + r.Name,
		"--publish", "127.0.0.1:" + publishPort(r.Port) + ":" + e.port}
	// Values travel in the docker process environment, never on its command line.
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		args = append(args, "--env", key)
	}
	started := false
	// Registered before the start: an interrupted or failed run can leave the container behind.
	defer func() {
		if err == nil {
			return
		}
		_, rmErr := docker(context.WithoutCancel(ctx), nil, nil, "rm", "--force", "--volumes", container)
		if started || ctx.Err() != nil {
			err = errors.Join(err, rmErr)
		}
	}()
	if _, err := docker(ctx, env, nil, append(args, r.Engine+":"+r.Version)...); err != nil {
		return PullResult{}, fmt.Errorf("start the local container: %w", err)
	}
	started = true
	if err := waitReady(ctx, docker, container, e.ready, r.ReadyTimeout, r.ReadyPoll); err != nil {
		return PullResult{}, err
	}
	if _, err := docker(ctx, nil, r.Dump, "exec", "--interactive", container, "sh", "-c", e.load); err != nil {
		return PullResult{}, fmt.Errorf("load the dump: %w", err)
	}
	res.Container = container
	if len(r.Masking) > 0 {
		res.Masked, err = dbmask.Apply(ctx, dbmask.Container{Runtime: dockerInput{docker}}, r.Engine, container, r.Masking)
		if err != nil {
			return PullResult{}, fmt.Errorf("mask the local copy: %w", err)
		}
	}
	out, err := docker(ctx, nil, nil, "port", container, e.port+"/tcp")
	if err != nil {
		return PullResult{}, fmt.Errorf("read the local port: %w", err)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	_, port, err := net.SplitHostPort(first)
	if err != nil {
		return PullResult{}, fmt.Errorf("read the local port from %q: %w", first, err)
	}
	u := url.URL{Scheme: e.scheme, User: url.UserPassword(e.user, password), Host: net.JoinHostPort(LoopbackHost, port), Path: "/" + db}
	res.URL = u.String()
	return res, nil
}

func publishPort(p int) string {
	if p <= 0 {
		return ""
	}
	return strconv.Itoa(p)
}

func refuseEncrypted(dump io.ReadSeeker) error {
	head := make([]byte, len(ageMagic))
	n, err := io.ReadFull(dump, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("read the dump: %w", err)
	}
	head = head[:n]
	if bytes.HasPrefix(head, zstdMagic) || bytes.HasPrefix(head, ageMagic) {
		return errors.New("this backup is stored compressed and encrypted; pull needs a raw dump, use a target without dump encryption")
	}
	if _, err := dump.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind the dump: %w", err)
	}
	return nil
}

func waitReady(ctx context.Context, docker DockerFunc, container, probe string, timeout, poll time.Duration) error {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	if poll <= 0 {
		poll = time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		_, err := docker(ctx, nil, nil, "exec", container, "sh", "-c", probe)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the local database did not become ready within %s: %w", timeout, err)
		case <-time.After(poll):
		}
	}
}

// dockerInput lets dbmask run its scripts in the local container.
type dockerInput struct{ docker DockerFunc }

func (d dockerInput) ExecWithInput(ctx context.Context, container string, cmd []string, input io.Reader) (io.ReadCloser, error) {
	out, err := d.docker(ctx, nil, input, append([]string{"exec", "--interactive", container}, cmd...)...)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(out)), nil
}
