//go:build darwin || linux

package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/experimental"
)

const terminalWait = 20 * time.Second

type screen struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type terminalRun struct {
	t    *testing.T
	out  *screen
	keys io.WriteCloser
	done chan error
}

// startInTerminal runs the built CLI under a pseudo terminal made by the system `script` tool.
func startInTerminal(t *testing.T, env []string, bin string, args ...string) *terminalRun {
	t.Helper()
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("no script tool for a pseudo terminal")
	}
	argv := append([]string{"sh", "-c", `stty rows 12 cols 80; exec "$0" "$@"`, bin}, args...)
	if runtime.GOOS == "darwin" {
		argv = append([]string{"-q", "/dev/null"}, argv...)
	} else {
		quoted := make([]string, len(argv))
		for i, a := range argv {
			quoted[i] = shellQuote(a)
		}
		argv = []string{"-qec", strings.Join(quoted, " "), "/dev/null"}
	}
	cmd := exec.CommandContext(t.Context(), "script", argv...) //nolint:gosec // the CLI this test built
	cmd.Env = env
	out := &screen{}
	cmd.Stdout, cmd.Stderr = out, out
	keys, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := &terminalRun{t: t, out: out, keys: keys, done: make(chan error, 1)}
	go func() { r.done <- cmd.Wait() }()
	return r
}

func (r *terminalRun) expect(want string) {
	r.t.Helper()
	deadline := time.Now().Add(terminalWait)
	for !strings.Contains(r.out.String(), want) {
		if time.Now().After(deadline) {
			r.t.Fatalf("never showed %q:\n%s", want, r.out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *terminalRun) send(keys string) {
	r.t.Helper()
	if _, err := io.WriteString(r.keys, keys); err != nil {
		r.t.Fatal(err)
	}
}

func (r *terminalRun) wait() string {
	r.t.Helper()
	select {
	case <-r.done: //nolint:errcheck // best effort in a test
	case <-time.After(terminalWait):
		r.t.Fatalf("still running:\n%s", r.out.String())
	}
	return r.out.String()
}

func TestTerminalEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "levelrail-cli")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil { //nolint:gosec // fixed args, temp output path
		t.Fatalf("build: %v\n%s", err, out)
	}
	opened := filepath.Join(dir, "opened")
	tools := map[string]string{
		"open":     "#!/bin/sh\necho \"$1\" >>" + shellQuote(opened) + "\n",
		"xdg-open": "#!/bin/sh\necho \"$1\" >>" + shellQuote(opened) + "\n",
		"pager":    "#!/bin/sh\necho PAGER-RAN\ncat\n",
	}
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil { //nolint:gosec // fake tools that must run
			t.Fatal(err)
		}
	}

	var deleted sync.Map
	apps := make([]string, 30)
	for i := range apps {
		apps[i] = `{"name":"app` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `"}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			deleted.Store(r.URL.Path, true)
		case r.URL.Path == "/api/v1/apps":
			_, _ = io.WriteString(w, "["+strings.Join(apps, ",")+"]")
		case r.URL.Path == "/api/v1/apps/web":
			_, _ = io.WriteString(w, `{"name":"web","domains":["web.example.test"]}`)
		case r.URL.Path == "/api/v1/apps/web/logs/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"line":"hello from web","stream":"stdout"}`+"\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	env := []string{
		"HOME=" + dir, "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), "TERM=xterm",
		"PAGER=" + filepath.Join(dir, "pager"), "LEVELRAIL_API_URL=" + srv.URL, "LEVELRAIL_TOKEN=test",
		// The built CLI reads its own environment: no update prompt, and the gated command is switched on.
		envNoUpdateCheck + "=1", experimental.EnvVar + "=" + string(experimental.GlobalEnvironments),
	}

	t.Run("dev shows its address while it runs", func(t *testing.T) {
		args, dockerHost := devFixture(t)
		r := startInTerminal(t, append(env, "DOCKER_HOST="+dockerHost), bin, args...)
		r.expect("Press Ctrl-C to stop")
		r.send("\x03")
		if out := r.wait(); !strings.Contains(out, "dashboard:") {
			t.Fatal(out)
		}
	})
	t.Run("a question comes after its text and no means no", func(t *testing.T) {
		r := startInTerminal(t, env, bin, "environments", "delete", "staging")
		r.expect("[y/N]")
		r.send("n\n")
		if out := r.wait(); !strings.Contains(out, "cancelled") {
			t.Fatal(out)
		}
		deleted.Range(func(k, _ any) bool { t.Errorf("deleted %v", k); return true })
	})
	t.Run("apps logs shows lines while it follows and ends on Ctrl-C", func(t *testing.T) {
		r := startInTerminal(t, env, bin, "apps", "logs", "web")
		r.expect("hello from web")
		r.send("\x03")
		r.wait()
	})
	t.Run("open prints the address and starts the browser", func(t *testing.T) {
		r := startInTerminal(t, env, bin, "open", "web")
		r.expect("opening ")
		r.wait()
		deadline := time.Now().Add(terminalWait)
		for {
			got, _ := os.ReadFile(opened) //nolint:gosec // our own temp file
			if strings.Contains(string(got), "web.example.test") {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("browser got %q", got)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	t.Run("a long list is paged and fits 80 columns", func(t *testing.T) {
		out := startInTerminal(t, env, bin, "apps", "list").wait()
		if !strings.Contains(out, "PAGER-RAN") {
			t.Fatal(out)
		}
		for _, line := range strings.Split(out, "\n") {
			if n := utf8.RuneCountInString(strings.TrimRight(line, "\r")); n > 80 {
				t.Errorf("%d columns: %q", n, line)
			}
		}
	})
	t.Run("--no-pager and a pipe do not page", func(t *testing.T) {
		if out := startInTerminal(t, env, bin, "apps", "list", "--no-pager").wait(); strings.Contains(out, "PAGER-RAN") {
			t.Error(out)
		}
		cmd := exec.CommandContext(t.Context(), bin, "apps", "list") //nolint:gosec // the CLI this test built
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil || strings.Contains(string(out), "PAGER-RAN") || !strings.Contains(string(out), "appaa") {
			t.Errorf("%v %s", err, out)
		}
	})
}

const fakeTerminalServer = `package main

import (
	"net/http"
	"os"
)

func main() {
	_ = http.ListenAndServe(os.Getenv("APP_HTTP_ADDR"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/brand" {
			http.NotFound(w, r)
		}
	}))
}
`

// devFixture builds a stand-in control plane and an engine socket, so dev starts without Docker.
func devFixture(t *testing.T) (args []string, dockerHost string) {
	t.Helper()
	// Short, since a unix socket path has a small length limit.
	dir, err := os.MkdirTemp("", "lr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	src, server := filepath.Join(dir, "main.go"), filepath.Join(dir, "server")
	if err := os.WriteFile(src, []byte(fakeTerminalServer), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", server, "main.go") //nolint:gosec // fixed args, temp output path
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the fake server: %v\n%s", err, out)
	}
	sock := filepath.Join(dir, "docker.sock")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	engine := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: terminalWait}
	go func() { _ = engine.Serve(l) }()
	t.Cleanup(func() { _ = engine.Close() })
	freePort := func() string {
		p, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		return strconv.Itoa(p.Addr().(*net.TCPAddr).Port)
	}
	return []string{"dev", "--bin", server, "--data-dir", filepath.Join(dir, "data"), "--port", freePort(), "--http-port", freePort(), "--https-port", freePort(), "--no-open"}, "unix://" + sock
}
