package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

const (
	defaultPagerCmd   = "less -FRX"
	pagerConfigFile   = "pager"
	envPager          = "PAGER"
	envPagerHold      = "APP_PAGER_HOLD"
	defaultPagerHold  = 500 * time.Millisecond
	pagerOffValue     = "off"
	fallbackTermLines = 24
)

// pagerSkipVerbs never page: they stream, prompt or hand the terminal to another program.
var pagerSkipVerbs = map[string]bool{
	"exec": true, "shell": true, "ssh": true, "login": true, "up": true,
	"__complete": true, "completion": true, "tui": true,
	// These detect the terminal from stdout or ask after printing, so they never page.
	"vm": true, "ports": true, "uninstall": true, "init": true, "setup": true, "connect": true,
}

// pagerStreamVerbs stay running or print while they wait, so held output would look like a hang.
var pagerStreamVerbs = map[string]bool{
	// Servers and tunnels that run until Ctrl-C.
	"dev": true, "builder": true, "port-forward": true,
	// Progress printed while the command waits on the server.
	"deploy": true, "rollback": true, "bench": true, "resilience": true, "import": true,
	"migrate": true, "recover": true, "cp": true,
	// The terminal belongs to the editor.
	"edit": true,
	// Ask, then work for minutes.
	"update": true, "self-update": true, "upgrade": true,
}

// pagerStreamPairs are the streaming or interactive parts of verbs whose other output is long.
var pagerStreamPairs = map[string]bool{
	// Tunnels, shells and local servers.
	"apps tunnel": true, "databases tunnel": true, "db tunnel": true, "databases connect": true, "db connect": true,
	"apps exec": true, "compose exec": true, "functions dev": true, "plugins dev": true,
	// Live output of a run, or a chat.
	"apps run": true, "pipelines run-local": true, "ai chat": true,
}

// activePager is the pager of this run, so a question can never be shown ahead of what it asks about.
var activePager *lazyPager

// extractNoPagerFlag strips --no-pager wherever it appears, like --no-color.
func extractNoPagerFlag(args []string) (remaining []string, set bool) {
	remaining = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			remaining = append(remaining, args[i:]...)
			break
		}
		if args[i] == "--no-pager" {
			set = true
			continue
		}
		remaining = append(remaining, args[i])
	}
	return remaining, set
}

// pagerCommand resolves the pager live on each run: the per-user config file wins,
// then $PAGER, then the default. "off" or an empty command disables paging.
func pagerCommand(prog string, lookup func(string) (string, bool)) []string {
	spec := defaultPagerCmd
	if v, ok := lookup(envPager); ok && strings.TrimSpace(v) != "" {
		spec = v
	}
	if dir, err := configDir(prog); err == nil {
		if b, err := os.ReadFile(filepath.Join(dir, pagerConfigFile)); err == nil && strings.TrimSpace(string(b)) != "" { //nolint:gosec // fixed file under the user's own config dir
			spec = strings.TrimSpace(string(b))
		}
	}
	if strings.EqualFold(spec, pagerOffValue) {
		return nil
	}
	return strings.Fields(spec)
}

// pagerWanted is true only for an interactive, non-streaming run on a real terminal.
func pagerWanted(args []string, noPager bool, stdoutTTY bool, lookup func(string) (string, bool)) bool {
	if noPager || forceCI || ciEnv(lookup) || !stdoutTTY || len(args) == 0 {
		return false
	}
	if pagerSkipVerbs[args[0]] || pagerStreamVerbs[args[0]] {
		return false
	}
	if len(args) > 1 && pagerStreamPairs[args[0]+" "+args[1]] {
		return false
	}
	for _, a := range args {
		switch a {
		case "-f", "--follow", "--watch", "-w", "--json", "--no-input", "--non-interactive":
			return false
		}
	}
	return true
}

// lazyPager buffers output until it is taller than the terminal, then pipes it
// through the pager. Short output goes straight to the terminal.
type lazyPager struct {
	dst     *os.File
	argv    []string
	maxRows int
	buf     bytes.Buffer
	cmd     *exec.Cmd
	pipe    io.WriteCloser
	dead    bool
	direct  bool // set by release: everything goes straight to the terminal
	mu      sync.Mutex
	hold    time.Duration // how long output may be held back before it is shown
	timer   *time.Timer
}

func (p *lazyPager) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.direct {
		return p.dst.Write(b)
	}
	if p.dead {
		return len(b), nil
	}
	if p.pipe != nil {
		return p.toPager(b)
	}
	p.buf.Write(b)
	// A slow command must not look frozen.
	if p.timer == nil && p.hold > 0 {
		p.timer = time.AfterFunc(p.hold, p.holdExpired)
	}
	if bytes.Count(p.buf.Bytes(), []byte{'\n'}) < p.maxRows {
		return len(b), nil
	}
	pending := p.buf.Bytes()
	if !p.start() {
		// Without a pager everything goes straight out, so nothing later is lost.
		_, err := p.dst.Write(pending)
		p.buf.Reset()
		p.direct = true
		return len(b), err
	}
	p.buf.Reset()
	_, _ = p.toPager(pending)
	return len(b), nil
}

// toPager swallows write errors once the user quits the pager early.
func (p *lazyPager) toPager(b []byte) (int, error) {
	if _, err := p.pipe.Write(b); err != nil {
		p.dead = true
	}
	return len(b), nil
}

func (p *lazyPager) start() bool {
	path, err := exec.LookPath(p.argv[0])
	if err != nil {
		return false
	}
	cmd := exec.CommandContext(context.Background(), path, p.argv[1:]...) //nolint:gosec // the user's own configured pager
	cmd.Stdout, cmd.Stderr = p.dst, os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	p.cmd, p.pipe = cmd, in
	return true
}

// holdExpired stops paging when the output is still short of a screen after the pause.
func (p *lazyPager) holdExpired() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipe == nil && !p.direct {
		p.releaseLocked()
	}
}

// pagerHold reads how long output is held, 0 turning the pause off.
func pagerHold(lookup func(string) (string, bool)) time.Duration {
	if v, ok := lookup(envPagerHold); ok {
		if d, err := time.ParseDuration(strings.TrimSpace(v)); err == nil && d >= 0 {
			return d
		}
	}
	return defaultPagerHold
}

// showsColor is false for a custom pager, which may print escape codes as text.
func (p *lazyPager) showsColor() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.direct {
		return true
	}
	if filepath.Base(p.argv[0]) != "less" {
		return false
	}
	for _, a := range p.argv[1:] {
		if a == "--RAW-CONTROL-CHARS" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a, "rR")) {
			return true
		}
	}
	return false
}

// release shows everything held back and stops paging, before the user is asked something.
func (p *lazyPager) release() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.releaseLocked()
}

func (p *lazyPager) releaseLocked() {
	if p.direct {
		return
	}
	p.stop()
	p.buf.Reset()
	p.pipe, p.direct = nil, true
}

// stop flushes short output or closes the pager and waits so the terminal is restored.
func (p *lazyPager) stop() {
	if p.pipe == nil {
		if p.buf.Len() > 0 && !p.dead {
			_, _ = p.dst.Write(p.buf.Bytes())
		}
		return
	}
	_ = p.pipe.Close()
	_ = p.cmd.Wait()
}

// finish shows what is left when the command ends.
func (p *lazyPager) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
	}
	if !p.direct {
		p.stop()
		p.direct = true
		p.buf.Reset()
	}
}

// startPager wraps stdout when paging applies and returns the writer plus its cleanup.
func startPager(prog string, args []string, noPager bool, stdout *os.File, lookup func(string) (string, bool)) (io.Writer, func()) {
	if !pagerWanted(args, noPager, isTerminal(stdout), lookup) {
		return stdout, func() {}
	}
	argv := pagerCommand(prog, lookup)
	if len(argv) == 0 {
		return stdout, func() {}
	}
	rows := fallbackTermLines
	if _, h, err := term.GetSize(int(stdout.Fd())); err == nil && h > 1 { //nolint:gosec // a file descriptor always fits an int
		rows = h
	}
	p := &lazyPager{dst: stdout, argv: argv, maxRows: rows - 1, hold: pagerHold(lookup)}
	activePager = p
	return p, func() {
		activePager = nil
		p.finish()
	}
}
