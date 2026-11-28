//go:build !windows

package buildahdriver_test

// TestLive_BuildahDriver* run the driver against the real buildah binary. They skip unless
// LEVELRAIL_LIVE_BUILDAH=1 and buildah is on PATH; a rootless host may also need STORAGE_DRIVER=vfs.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/buildahdriver"
	"github.com/glincker/levelrail/internal/build/drivertest"
)

const (
	liveBase       = "docker.io/library/alpine:3.20"
	liveBuildLimit = 5 * time.Minute
	liveSecret     = "live-secret-value-7731"
)

func liveSkip(t *testing.T) string {
	t.Helper()
	if os.Getenv("LEVELRAIL_LIVE_BUILDAH") != "1" {
		t.Skip("set LEVELRAIL_LIVE_BUILDAH=1 to run against a real buildah")
	}
	bin, err := exec.LookPath("buildah")
	if err != nil {
		t.Skip("buildah is not on PATH")
	}
	return bin
}

func liveOut(t *testing.T, name string, args ...string) (string, error) {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput() //nolint:gosec // fixed test probes
	return strings.TrimSpace(string(out)), err
}

func liveDockerDaemon() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	return exec.Command("docker", "info").Run() == nil //nolint:gosec // fixed probe
}

func liveDriver(t *testing.T) (*buildahdriver.Driver, bool) {
	t.Helper()
	bin := liveSkip(t)
	ver, _ := liveOut(t, bin, "--version")
	t.Logf("real buildah: %s (STORAGE_DRIVER=%q)", ver, os.Getenv("STORAGE_DRIVER"))
	daemon := liveDockerDaemon()
	d, err := buildahdriver.New(context.Background(), buildahdriver.Config{Binary: bin, DockerDaemon: daemon, CancelGrace: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("platforms %v docker daemon %v", d.Describe().Capabilities.Platforms, daemon)
	return d, daemon
}

func liveProject(t *testing.T, dockerfile string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const liveDockerfile = "FROM " + liveBase + "\nRUN echo built > /built.txt\nCOPY hello.txt /hello.txt\n"

// liveBuild builds through Build when a daemon can receive the image, else through SolveRemote into out.
func liveBuild(t *testing.T, d *Driver, daemon bool, req build.Request, out io.Writer, onEvent func(build.ProgressEvent)) (*build.Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveBuildLimit)
	defer cancel()
	if daemon {
		return d.Build(ctx, req, onEvent)
	}
	return d.SolveRemote(ctx, build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: req.ContextDir, Tag: req.Tag, NoCache: req.NoCache}, out, onEvent)
}

// Driver aliases the concrete type so the helper signature stays short.
type Driver = buildahdriver.Driver

func TestLive_BuildahDriver_BuildAndCache(t *testing.T) {
	d, daemon := liveDriver(t)
	// The nonce keeps layers from an earlier run out of the first build, so its cache verdict is a miss.
	dir := liveProject(t, liveDockerfile+"RUN echo "+strconv.FormatInt(time.Now().UnixNano(), 10)+"\n")
	tag := "lr-live-cache:latest"
	run := func(label string) map[string]string {
		var mu sync.Mutex
		var events []build.ProgressEvent
		res, err := liveBuild(t, d, daemon, build.Request{ContextDir: dir, Tag: tag}, io.Discard, func(ev build.ProgressEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
			if ev.Log != "" {
				t.Logf("%s [%s] %s", label, ev.Stage, ev.Log)
			}
		})
		if err != nil {
			t.Fatalf("%s build: %v", label, err)
		}
		if res.Tag != tag {
			t.Fatalf("result tag %q", res.Tag)
		}
		if err := drivertest.ValidateProgress(events, d.Describe().Capabilities); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		states := map[string]string{}
		seen := map[string]bool{}
		for _, ev := range events {
			seen[ev.Stage] = true
			if ev.Completed {
				states[ev.Stage] = ev.CacheState
			}
		}
		for _, st := range []string{"source", "build", "export", "push"} {
			if !seen[st] {
				t.Errorf("%s: stage %q never reported (stages %v)", label, st, seen)
			}
		}
		t.Logf("%s cache states per stage: %v", label, states)
		return states
	}
	first := run("first")
	second := run("second")
	if first["build"] == build.CacheStateHit {
		t.Errorf("first build of a fresh image reported a cache hit: %v", first)
	}
	if got := second["build"]; got != build.CacheStateHit && got != build.CacheStateUnknown {
		t.Errorf("second identical build: build stage cache state %q, want hit or unknown (%v)", got, second)
	}
}

func TestLive_BuildahDriver_Conformance(t *testing.T) {
	d, daemon := liveDriver(t)
	if !daemon {
		t.Skip("conformance delivers through Build, which needs a docker daemon here")
	}
	mk := func(df string) string { return liveProject(t, df) }
	okDir := mk("FROM " + liveBase + "\nRUN --mount=type=secret,id=tok test -s /run/secrets/tok\nCOPY hello.txt /hello.txt\n")
	slowDir := mk("FROM " + liveBase + "\nRUN sleep 90\n")
	failDir := mk("FROM " + liveBase + "\nRUN false\n")
	drivertest.Conformance(t, func(*testing.T) drivertest.Subject {
		return drivertest.Subject{
			Driver:      d,
			Request:     build.Request{ContextDir: okDir, Tag: "lr-live-conf-ok:latest", Secrets: map[string][]byte{"tok": []byte(liveSecret)}},
			SlowRequest: build.Request{ContextDir: slowDir, Tag: "lr-live-conf-slow:latest"},
			FailRequest: build.Request{ContextDir: failDir, Tag: "lr-live-conf-fail:latest"},
			Secret:      liveSecret,
			Working:     d.Running,
		}
	})
}

func liveSolve(t *testing.T, d *Driver, dir, tag string) []byte {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), liveBuildLimit)
	defer cancel()
	if _, err := d.SolveRemote(ctx, build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: dir, Tag: tag}, &out, nil); err != nil {
		t.Fatalf("SolveRemote: %v", err)
	}
	return out.Bytes()
}

func TestLive_BuildahDriver_SolveRemoteArchive(t *testing.T) {
	d, _ := liveDriver(t)
	tag := "lr-live-remote:latest"
	raw := liveSolve(t, d, liveProject(t, liveDockerfile), tag)
	t.Logf("archive bytes %d", len(raw))
	var manifest []struct {
		Config   string
		RepoTags []string
		Layers   []string
	}
	names := []string{}
	tr := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("archive is not a tar: %v", err)
		}
		names = append(names, h.Name)
		if h.Name == "manifest.json" {
			if err := json.NewDecoder(tr).Decode(&manifest); err != nil {
				t.Fatalf("manifest.json: %v", err)
			}
		}
	}
	t.Logf("archive entries %v", names)
	if len(manifest) != 1 || len(manifest[0].Layers) == 0 || manifest[0].Config == "" {
		t.Fatalf("manifest.json is not a docker-archive manifest: %+v", manifest)
	}
	t.Logf("manifest RepoTags %v layers %d", manifest[0].RepoTags, len(manifest[0].Layers))
	if len(manifest[0].RepoTags) == 0 {
		t.Error("archive carries no RepoTags, docker load would restore no name")
	}
	if _, err := exec.LookPath("docker"); err == nil && liveDockerDaemon() {
		f := filepath.Join(t.TempDir(), "image.tar")
		if err := os.WriteFile(f, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := liveOut(t, "docker", "load", "-i", f)
		t.Logf("docker load: %s", out)
		if err != nil {
			t.Fatalf("docker load rejected the archive: %v", err)
		}
	} else {
		t.Log("docker load check skipped: no docker daemon")
	}
}

func liveProcs(pattern string) string {
	out, _ := exec.Command("pgrep", "-af", pattern).CombinedOutput() //nolint:gosec // fixed probe
	return strings.TrimSpace(string(out))
}

func TestLive_BuildahDriver_CancelKillsTree(t *testing.T) {
	d, daemon := liveDriver(t)
	// A marker no other process carries, so pgrep sees only this build's tree.
	dir := liveProject(t, "FROM "+liveBase+"\nRUN sleep 61\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = liveOut(t, "buildah", "rm", "--all")
	sleeping := make(chan struct{})
	var once sync.Once
	done := make(chan error, 1)
	go func() {
		_, err := liveBuild2(ctx, d, daemon, dir, "lr-live-cancel:latest", func(ev build.ProgressEvent) {
			if strings.Contains(ev.Log, "RUN sleep 61") {
				once.Do(func() { close(sleeping) })
			}
		})
		done <- err
	}()
	select {
	case <-sleeping:
	case err := <-done:
		t.Fatalf("build ended before the slow step started: %v", err)
	case <-time.After(3 * time.Minute):
		t.Fatal("the slow step never started")
	}
	deadline := time.Now().Add(30 * time.Second)
	for liveProcs("^sleep 61$") == "" && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("tree before cancel:\n%s", liveProcs("^sleep 61$"))
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want canceled, got %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("Build did not return after cancel")
	}
	// Build has returned: nothing of the tree may still run, with no grace period.
	if left := liveProcs("^sleep 61$"); left != "" {
		t.Errorf("processes survived cancel:\n%s", left)
	}
	if left := liveProcs("lr-live-cancel"); left != "" {
		t.Errorf("buildah survived cancel:\n%s", left)
	}
	ctrs, _ := liveOut(t, "buildah", "containers")
	t.Logf("buildah containers after cancel:\n%s", ctrs)
	if strings.Contains(ctrs, "working-container") {
		t.Error("a working container was left behind by the cancelled build")
	}
}

func liveBuild2(ctx context.Context, d *Driver, daemon bool, dir, tag string, onEvent func(build.ProgressEvent)) (*build.Result, error) {
	if daemon {
		return d.Build(ctx, build.Request{ContextDir: dir, Tag: tag}, onEvent)
	}
	return d.SolveRemote(ctx, build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: dir, Tag: tag}, io.Discard, onEvent)
}

func TestLive_BuildahDriver_SecretNeverLeaks(t *testing.T) {
	d, _ := liveDriver(t)
	dir := liveProject(t, "FROM "+liveBase+"\nRUN --mount=type=secret,id=tok test -s /run/secrets/tok && echo secret-was-mounted\n")
	var logs strings.Builder
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), liveBuildLimit)
	defer cancel()
	_, err := d.SolveRemote(ctx, build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: dir, Tag: "lr-live-secret:latest"}, &out, func(ev build.ProgressEvent) {
		logs.WriteString(ev.Log + ev.Step + ev.Error + "\n")
	})
	if err == nil {
		t.Log("remote request carries no secrets field, so the mount is expected to fail the build")
	}
	// The remote path has no secrets, so run the Build path when a daemon exists.
	if liveDockerDaemon() {
		d2, _ := liveDriver(t)
		logs.Reset()
		out.Reset()
		_, err := d2.Build(ctx, build.Request{ContextDir: dir, Tag: "lr-live-secret:latest", Secrets: map[string][]byte{"tok": []byte(liveSecret)}}, func(ev build.ProgressEvent) {
			logs.WriteString(ev.Log + ev.Step + ev.Error + "\n")
		})
		if err != nil {
			t.Fatalf("build with secret: %v", err)
		}
		if !strings.Contains(logs.String(), "secret-was-mounted") {
			t.Errorf("the secret mount was not usable in the build: %s", logs.String())
		}
		hist, _ := liveOut(t, "docker", "history", "--no-trunc", "lr-live-secret:latest")
		if strings.Contains(hist, liveSecret) {
			t.Error("secret value in docker history")
		}
		saved, err := exec.Command("docker", "save", "lr-live-secret:latest").Output() //nolint:gosec // fixed probe
		if err != nil {
			t.Fatalf("docker save: %v", err)
		}
		out.Write(saved)
	}
	if strings.Contains(logs.String(), liveSecret) {
		t.Error("secret value in build logs")
	}
	if out.Len() > 0 && liveTarContains(t, out.Bytes(), liveSecret) {
		t.Error("secret value inside the image archive")
	}
}

// liveTarContains scans every archive member, and every layer inside it, for needle.
func liveTarContains(t *testing.T, raw []byte, needle string) bool {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := tr.Next()
		if err != nil {
			return false
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		body, _ := io.ReadAll(tr)
		if len(body) > 2 && body[0] == 0x1f && body[1] == 0x8b {
			if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
				body, _ = io.ReadAll(zr)
			}
		}
		if bytes.Contains(body, []byte(needle)) {
			return true
		}
		if len(body) > 512 && liveTarContains(t, body, needle) {
			return true
		}
	}
}
