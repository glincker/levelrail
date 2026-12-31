// Package dokkussh runs read-only dokku subcommands on an old host over the
// SSH login the docker-ssh import already uses (same host key pinning and
// address policy). It lives apart from dockerssh, which never runs commands.
package dokkussh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/dockerssh"
	"github.com/glincker/levelrail/internal/lazyre"
)

// argRe is the only shape an argument may have, so a command line needs no
// shell quoting: names and subcommands like config:export or postgres:links.
var argRe = lazyre.New(`^[a-z0-9][a-z0-9:_-]{0,80}$`)

// readOnlySubcommands is every subcommand the importer may run, besides the
// per-engine :list and :links reads checked in allowed.
var readOnlySubcommands = map[string]bool{
	"apps:list": true, "config:export": true, "domains:report": true, "ports:report": true,
	"storage:report": true, "ps:scale": true, "builder:report": true, "git:report": true,
	"letsencrypt:report": true,
}

// ErrNotAllowed means the command is not on the read-only list.
var ErrNotAllowed = errors.New("dokkussh: command is not on the read-only list")

// ErrTooLarge means a command printed more than the output cap.
var ErrTooLarge = errors.New("dokkussh: command output is over the size limit")

// Runner runs dokku subcommands over one lazily opened SSH connection.
type Runner struct {
	Cfg dockerssh.Config
	// CommandTimeout bounds one command and MaxOutput caps what it may print.
	CommandTimeout time.Duration
	MaxOutput      int64

	mu       sync.Mutex
	client   *ssh.Client
	warnings []string
}

func allowed(args []string) error {
	// ref: 1438d787f211
	if len(args) == 0 {
		return ErrNotAllowed
	}
	for _, a := range args {
		if !argRe.MatchString(a) {
			return fmt.Errorf("%w: unsafe argument", ErrNotAllowed)
		}
	}
	if readOnlySubcommands[args[0]] {
		return nil
	}
	engine, verb, ok := strings.Cut(args[0], ":")
	if ok && (verb == "list" || verb == "links") && engine != "" && !strings.Contains(engine, ":") {
		return nil
	}
	return ErrNotAllowed
}

func (r *Runner) connect(ctx context.Context) (*ssh.Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client != nil {
		return r.client, nil
	}
	c, warns, err := dockerssh.Dial(ctx, r.Cfg)
	if err != nil {
		return nil, err
	}
	r.client, r.warnings = c, warns
	return c, nil
}

// Warnings lists caveats of the connection, such as a skipped host key check.
func (r *Runner) Warnings() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.warnings...)
}

// Close ends the SSH connection and wipes the held credentials.
func (r *Runner) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Cfg.Wipe()
	if r.client == nil {
		return nil
	}
	err := r.client.Close()
	r.client = nil
	return err
}

type capWriter struct {
	buf   bytes.Buffer
	limit int64
	over  bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if int64(w.buf.Len()+len(p)) > w.limit {
		w.over = true
		return 0, ErrTooLarge
	}
	return w.buf.Write(p)
}

// RunDokku runs "dokku <args...>" and returns its standard output.
func (r *Runner) RunDokku(ctx context.Context, args []string) ([]byte, error) {
	if err := allowed(args); err != nil {
		return nil, err
	}
	return r.run(ctx, "dokku "+args[0], "dokku "+strings.Join(args, " "))
}

// run executes one command line that an allowlist already built.
func (r *Runner) run(ctx context.Context, label, line string) ([]byte, error) {
	client, err := r.connect(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open ssh session: %w", err)
	}
	defer func() { _ = sess.Close() }()
	out := &capWriter{limit: r.MaxOutput}
	sess.Stdout = out
	// Stderr is dropped: Dokku prints banners and warnings there, never data.
	done := make(chan error, 1)
	go func() { done <- sess.Run(line) }()
	timer := time.NewTimer(r.CommandTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if out.over {
			return nil, ErrTooLarge
		}
		if err != nil {
			return nil, fmt.Errorf("%s failed on the host: %w", label, err)
		}
		return out.buf.Bytes(), nil
	case <-timer.C:
		return nil, fmt.Errorf("%s timed out", label)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
