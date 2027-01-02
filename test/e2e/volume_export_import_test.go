package e2e

// This file also holds the helpers shared by the Batch 38 live tests: each
// boots its own control plane binary and drives it over HTTP. They run only
// with LEVELRAIL_LIVE_E2E set and remove just the Docker resources that carry
// their run token.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	liveImage        = "nginx:1.27-alpine"
	liveAdminUser    = "levelrail-test-admin"
	liveAdminPass    = "levelrail-test-Passw0rd-fixture-only"
	liveDeployWait   = 5 * time.Minute
	liveRequestLimit = 4 * time.Minute
)

type liveCP struct {
	base   string
	token  string
	client *http.Client
	log    *lockedLog
}

func startLiveCP(t *testing.T) *liveCP {
	t.Helper()
	if testing.Short() {
		t.Skip("live Docker test: skipped under -short")
	}
	if os.Getenv("LEVELRAIL_LIVE_E2E") == "" {
		t.Skip("live Docker test: set LEVELRAIL_LIVE_E2E=1 on a disposable host to run it")
	}
	if out, err := exec.CommandContext(context.Background(), "docker", "version").CombinedOutput(); err != nil {
		t.Skipf("live Docker test: Docker is not available: %v: %s", err, out)
	}
	raw := make([]byte, 3)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("run token: %v", err)
	}
	cp := &liveCP{token: hex.EncodeToString(raw), log: &lockedLog{}}

	work := t.TempDir()
	bin := filepath.Join(work, "cp")
	build := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "./cmd/levelrail") //nolint:gosec // test-only, fixed arguments
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build control plane: %v: %s", err, out)
	}

	// Registered before the process starts, so it runs after the process stops.
	t.Cleanup(func() { cp.removeDockerResources(t) })

	addr := liveFreeAddr(t)
	cp.base = "http://" + addr
	env := make([]string, 0, len(os.Environ())+12)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "APP_") {
			env = append(env, kv)
		}
	}
	env = append(env,
		"APP_DATA_DIR="+filepath.Join(work, "data"),
		"APP_HTTP_ADDR="+addr,
		"APP_AGENT_ADDR=127.0.0.1:0",
		"APP_INGRESS_HTTP_ADDR=127.0.0.1:0",
		"APP_INGRESS_HTTPS_ADDR=127.0.0.1:0",
		"APP_INGRESS_ADMIN_ADDR=off",
		"APP_ADMIN_USERNAME="+liveAdminUser,
		"APP_ADMIN_PASSWORD="+liveAdminPass,
		"APP_BACKUP_LOCAL_ROOT="+filepath.Join(work, "backups"),
		"APP_PREVIEW_SWEEP_INTERVAL=2s",
	)
	server := exec.CommandContext(context.Background(), bin) //nolint:gosec // test-only, binary built above
	server.Env = env
	server.Stdout, server.Stderr = cp.log, cp.log
	if err := server.Start(); err != nil {
		t.Fatalf("start control plane: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = server.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			_ = server.Process.Kill()
			<-exited
		}
		if t.Failed() {
			out := cp.log.String()
			if len(out) > 8000 {
				out = out[len(out)-8000:]
			}
			t.Logf("control plane log tail:\n%s", out)
		}
	})

	probe := &http.Client{Timeout: 2 * time.Second}
	liveEventually(t, 90*time.Second, "control plane to answer", func() (bool, string) {
		select {
		case <-exited:
			t.Fatalf("control plane exited early:\n%s", cp.log.String())
		default:
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, cp.base+"/api/v1/apps", nil)
		if err != nil {
			return false, err.Error()
		}
		resp, err := probe.Do(req)
		if err != nil {
			return false, err.Error()
		}
		_ = resp.Body.Close()
		return true, ""
	})
	cp.client = loginE2EClient(t, cp.base, liveAdminUser, liveAdminPass)
	cp.client.Timeout = liveRequestLimit
	// The janitor prunes Docker by default, which must never happen from a test.
	cp.must(t, http.MethodPut, "/api/v1/system/janitor/policy", map[string]any{"enabled": false}, nil)
	return cp
}

func liveFreeAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick a free port: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func liveEventually(t *testing.T, timeout time.Duration, what string, check func() (bool, string)) {
	t.Helper()
	deadline := time.After(timeout)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		ok, last := check()
		if ok {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("timed out after %s waiting for %s: %s", timeout, what, last)
		case <-tick.C:
		}
	}
}

func (cp *liveCP) name(base string) string { return "levelrail-test-" + base + "-" + cp.token }

func (cp *liveCP) do(t *testing.T, method, urlPath, contentType string, body []byte) (status int, respBody []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, cp.base+urlPath, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("%s %s: %v", method, urlPath, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := cp.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, urlPath, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, urlPath, err)
	}
	return resp.StatusCode, out
}

func (cp *liveCP) json(t *testing.T, method, urlPath string, in any) (status int, respBody []byte) {
	t.Helper()
	var body []byte
	contentType := ""
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			t.Fatalf("encode request: %v", err)
		}
		contentType = "application/json"
	}
	return cp.do(t, method, urlPath, contentType, body)
}

// must fails on a non 2xx answer and decodes the body into out when given.
func (cp *liveCP) must(t *testing.T, method, urlPath string, in, out any) {
	t.Helper()
	status, body := cp.json(t, method, urlPath, in)
	if status < 200 || status > 299 {
		t.Fatalf("%s %s: status %d: %s", method, urlPath, status, body)
	}
	if out == nil {
		return
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("%s %s: decode: %v: %s", method, urlPath, err, body)
	}
}

func (cp *liveCP) waitReady(t *testing.T, statusPath string) {
	t.Helper()
	liveEventually(t, liveDeployWait, "Ready at "+statusPath, func() (bool, string) {
		code, body := cp.json(t, http.MethodGet, statusPath, nil)
		if code != http.StatusOK {
			return false, string(body)
		}
		var wrapped struct {
			Conditions []struct{ Type, Status string } `json:"conditions"`
		}
		if err := json.Unmarshal(body, &wrapped); err != nil {
			if err := json.Unmarshal(body, &wrapped.Conditions); err != nil {
				return false, string(body)
			}
		}
		for _, c := range wrapped.Conditions {
			if c.Type == "Ready" && c.Status == "True" {
				return true, ""
			}
		}
		return false, string(body)
	})
}

func (cp *liveCP) waitAppReady(t *testing.T, app string) {
	t.Helper()
	cp.waitReady(t, "/api/v1/apps/"+app+"/status")
}

func (cp *liveCP) createApp(t *testing.T, app string, extra map[string]any) {
	t.Helper()
	body := map[string]any{"name": app, "image": liveImage, "port": 80}
	for k, v := range extra {
		body[k] = v
	}
	cp.must(t, http.MethodPost, "/api/v1/apps", body, nil)
}

func liveDocker(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), "docker", args...).CombinedOutput() //nolint:gosec // test-only, test-built args
	return strings.TrimSpace(string(out)), err
}

// runningContainer returns the id of one running container whose name holds name.
func liveRunningContainer(t *testing.T, name string) string {
	t.Helper()
	out, err := liveDocker(t, "ps", "-q", "--filter", "name="+name)
	if err != nil {
		t.Fatalf("docker ps: %v: %s", err, out)
	}
	id, _, _ := strings.Cut(out, "\n")
	return id
}

func (cp *liveCP) removeDockerResources(t *testing.T) {
	t.Helper()
	filter := "name=" + cp.token
	for _, kind := range []struct{ list, remove []string }{
		{[]string{"ps", "-aq"}, []string{"rm", "-f"}},
		{[]string{"volume", "ls", "-q"}, []string{"volume", "rm"}},
		{[]string{"network", "ls", "-q"}, []string{"network", "rm"}},
	} {
		out, err := liveDocker(t, append(kind.list, "--filter", filter)...)
		if err != nil {
			t.Errorf("cleanup list %v: %v: %s", kind.list, err, out)
			continue
		}
		for _, id := range strings.Fields(out) {
			if res, err := liveDocker(t, append(append([]string{}, kind.remove...), id)...); err != nil {
				t.Errorf("cleanup %v %s: %v: %s", kind.remove, id, err, res)
			}
		}
	}
}

func liveTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("tar write: %v", err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatalf("close archive: %v", err)
	}
	return buf.Bytes()
}

// liveTarFiles returns the regular files of a tar stream by cleaned name.
func liveTarFiles(t *testing.T, r io.Reader) map[string]string {
	t.Helper()
	files := map[string]string{}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatalf("read tar: %v", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar entry %s: %v", hdr.Name, err)
		}
		files[strings.TrimPrefix(path.Clean("/"+hdr.Name), "/")] = string(content)
	}
}

func liveTarGzFiles(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open gzip: %v: %.200s", err, data)
	}
	return liveTarFiles(t, zr)
}

func TestVolumeExportImport_Live(t *testing.T) {
	cp := startLiveCP(t)
	source, target := cp.name("vol-src"), cp.name("vol-dst")
	volumes := map[string]any{"volumes": []map[string]string{{"name": "data", "container_path": "/data"}}}
	for _, app := range []string{source, target} {
		cp.createApp(t, app, volumes)
		cp.waitAppReady(t, app)
		cp.must(t, http.MethodPost, "/api/v1/apps/"+app+"/stop", nil, nil)
		liveEventually(t, time.Minute, app+" to stop", func() (bool, string) {
			id := liveRunningContainer(t, app)
			return id == "", "still running " + id
		})
	}
	volume := func(app, op string) string { return "/api/v1/apps/" + app + "/volumes/data/" + op }
	importInto := func(app string, archive []byte) (int, []byte) {
		return cp.do(t, http.MethodPost, volume(app, "import"), "application/gzip", archive)
	}
	export := func(app string) []byte {
		code, body := cp.do(t, http.MethodGet, volume(app, "export"), "", nil)
		if code != http.StatusOK {
			t.Fatalf("export %s: status %d: %s", app, code, body)
		}
		return body
	}
	want := map[string]string{"hello.txt": "hello from the volume\n", "nested/two.txt": "two\n"}
	check := func(app string, archive []byte) {
		got := liveTarGzFiles(t, archive)
		for name, content := range want {
			if got[name] != content {
				t.Errorf("%s export %s = %q, want %q (files %v)", app, name, got[name], content, got)
			}
		}
	}

	if code, body := importInto(source, liveTarGz(t, want)); code != http.StatusOK {
		t.Fatalf("import into the empty source volume: status %d: %s", code, body)
	}
	exported := export(source)
	check(source, exported)

	if code, body := importInto(target, exported); code != http.StatusOK {
		t.Fatalf("import into the empty target volume: status %d: %s", code, body)
	}
	check(target, export(target))

	code, body := importInto(target, liveTarGz(t, map[string]string{"other.txt": "other"}))
	if code != http.StatusConflict {
		t.Fatalf("import over a full volume: status %d, want 409: %s", code, body)
	}
	after := liveTarGzFiles(t, export(target))
	if _, ok := after["other.txt"]; ok || after["hello.txt"] != want["hello.txt"] {
		t.Errorf("refused import changed the volume: %v", after)
	}
}
