//go:build !windows

package buildahdriver_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/buildahdriver"
	"github.com/glincker/levelrail/internal/build/drivertest"
)

const (
	testSecret  = "s3cr3t-value-0042"
	testToken   = "tok-registry-9981" //nolint:gosec // fixture value
	okTag       = "ok:latest"
	failTag     = "fail:latest"
	slowTag     = "slow:latest"
	stubbornTag = "stubborn:latest"
)

// fakeScript stands in for buildah: it prints scripted STEP lines by tag and records argv and secret files in dir.
const fakeScript = `#!/bin/sh
D="%s"
echo "$@" >> "$D/argv.log"
case "$1" in
--version) echo "buildah version 1.37.0 (image-spec 1.1.0)"; exit 0;;
info) echo '{"host":{"os":"linux","arch":"amd64"}}'; exit 0;;
esac
prev=""
tag=""
dg=""
for a in "$@"; do
  case "$prev" in
  -t) tag="$a";;
  --digestfile) dg="$a";;
  --authfile) cat "$a" > "$D/auth.seen"; ls -l "$a" | cut -c1-10 > "$D/auth.perm";;
  --secret) src="${a#*src=}"; cat "$src" > "$D/secret.seen"; ls -l "$src" | cut -c1-10 > "$D/secret.perm";;
  esac
  prev="$a"
done
if [ "$1" = "push" ]; then
  case "$3" in docker-archive:*) f="${3#docker-archive:}"; printf 'TARBYTES' > "${f%%:*}"; echo "$3" > "$D/archive.dest"; exit 0;; esac
  [ -n "$dg" ] && echo "sha256:0000000000000000000000000000000000000000000000000000000000000001" > "$dg"
  echo "Writing manifest to image destination"
  exit 0
fi
case "$tag" in
fail:latest)
  echo "STEP 1/2: FROM alpine"
  echo "STEP 2/2: RUN false"
  echo "error building at STEP RUN false" >&2
  exit 1;;
golden:latest)
  cat "$D/golden.txt";;
slow:latest|stubborn:latest)
  echo "STEP 1/3: FROM alpine"
  echo "STEP 2/3: RUN sleep 300"
  [ "$tag" = "stubborn:latest" ] && trap '' TERM
  sleep 300 &
  echo $! > "$D/child.pid"
  wait;;
*)
  echo "STEP 1/4: FROM alpine"
  echo "STEP 2/4: RUN npm ci"
  echo "--> Using cache aaa"
  echo "--> aaa"
  echo "STEP 3/4: COPY . /app"
  echo "--> bbb"
  echo "STEP 4/4: RUN npm run build"
  echo "COMMIT $tag"
  echo "Successfully tagged localhost/$tag";;
esac
`

func install(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(fakeScript, "%s", dir, 1)
	if err := os.WriteFile(filepath.Join(bin, "buildah"), []byte(script), 0o700); err != nil { //nolint:gosec // test stub must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func newDriver(t *testing.T, cfg buildahdriver.Config) *buildahdriver.Driver {
	t.Helper()
	if cfg.CancelGrace == 0 {
		cfg.CancelGrace = 300 * time.Millisecond
	}
	d, err := buildahdriver.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestConformance(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	ctx := t.TempDir()
	drivertest.Conformance(t, func(*testing.T) drivertest.Subject {
		return drivertest.Subject{
			Driver:      d,
			Request:     build.Request{ContextDir: ctx, Tag: okTag, Secrets: map[string][]byte{"tok": []byte(testSecret)}},
			SlowRequest: build.Request{ContextDir: ctx, Tag: slowTag},
			FailRequest: build.Request{ContextDir: ctx, Tag: failTag},
			Secret:      testSecret,
			Working:     d.Running,
		}
	})
	// The pid file is absent when the cancel landed before the stub started its child.
	if raw, err := os.ReadFile(filepath.Join(dir, "child.pid")); err == nil { //nolint:gosec // test temp dir
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && alive(pid) {
			t.Fatalf("child %d of a cancelled build is still alive", pid)
		}
	}
}

func TestArgvHasNoSecretAndSecretsUseFiles(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	ctxDir := t.TempDir()
	req := build.Request{
		ContextDir: ctxDir, Tag: okTag, NoCache: true, Network: build.NetworkNone,
		BuildArgs: map[string]string{"B": "2", "A": "1"},
		Secrets:   map[string][]byte{"tok": []byte(testSecret)},
	}
	if _, err := d.Build(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	argv := read(t, dir, "argv.log")
	if strings.Contains(argv, testSecret) {
		t.Fatalf("secret value in argv: %s", argv)
	}
	for _, want := range []string{"--layers", "--no-cache", "--network=none", "--build-arg A=1 --build-arg B=2", "--secret id=tok,src="} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv lacks %q: %s", want, argv)
		}
	}
	if got := read(t, dir, "secret.seen"); got != testSecret {
		t.Fatalf("secret file content %q", got)
	}
	if got := strings.TrimSpace(read(t, dir, "secret.perm")); got != "-rw-------" {
		t.Fatalf("secret file mode %q", got)
	}
	src := argv[strings.Index(argv, "src=")+4:]
	src = strings.Fields(src)[0]
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("secret file still exists after build: %v", err)
	}
	if !strings.Contains(argv, "push "+okTag+" docker-daemon:"+okTag) {
		t.Fatalf("no docker-daemon delivery: %s", argv)
	}
}

func TestPullBaseUsesTheRegistry(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	ctxDir := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ctxDir, "Dockerfile"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runs := map[string]func() error{
		"local": func() error {
			_, err := d.Build(context.Background(), build.Request{ContextDir: ctxDir, Tag: okTag, PullBase: true}, nil)
			return err
		},
		"remote": func() error {
			_, err := d.SolveRemote(context.Background(), build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: ctxDir, Tag: okTag, NoCache: true}, &bytes.Buffer{}, nil)
			return err
		},
	}
	for name, run := range runs {
		if err := os.WriteFile(filepath.Join(dir, "argv.log"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		write("ARG B=localhost/other\nFROM $B\n")
		if err := run(); err == nil || !strings.Contains(err.Error(), "localhost/other") {
			t.Errorf("%s build on a localhost image = %v, want a refusal", name, err)
		}
		write("FROM alpine\n")
		if err := run(); err != nil {
			t.Fatal(err)
		}
		if argv := read(t, dir, "argv.log"); !strings.Contains(argv, "--pull=always") {
			t.Errorf("%s argv lacks --pull=always: %s", name, argv)
		}
	}
}

func TestPushUsesAuthFileNotArgv(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{})
	req := build.Request{ContextDir: t.TempDir(), Tag: okTag, Push: &build.PushGrant{Ref: "reg.example:5000/app:v1", Token: testToken, Insecure: true}}
	res, err := d.Build(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Digest, "sha256:") {
		t.Fatalf("digest %q", res.Digest)
	}
	if argv := read(t, dir, "argv.log"); strings.Contains(argv, testToken) || !strings.Contains(argv, "--tls-verify=false") {
		t.Fatalf("unexpected argv: %s", argv)
	}
	if got := strings.TrimSpace(read(t, dir, "auth.perm")); got != "-rw-------" {
		t.Fatalf("auth file mode %q", got)
	}
	if !strings.Contains(read(t, dir, "auth.seen"), "reg.example:5000") {
		t.Fatal("auth file does not name the registry host")
	}
}

func TestStageEventsAndCacheState(t *testing.T) {
	install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	var events []build.ProgressEvent
	if _, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: okTag}, func(ev build.ProgressEvent) { events = append(events, ev) }); err != nil {
		t.Fatal(err)
	}
	if err := drivertest.ValidateProgress(events, d.Describe().Capabilities); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, ev := range events {
		if ev.Completed {
			states[ev.Stage] = ev.CacheState
		}
	}
	if states["install"] != build.CacheStateHit || states["build"] != build.CacheStateMiss || states["source"] != build.CacheStateUnknown {
		t.Fatalf("cache states %v events %+v", states, events)
	}
}

func TestUnsupportedRequests(t *testing.T) {
	install(t)
	d := newDriver(t, buildahdriver.Config{})
	cases := map[string]build.Request{
		"no delivery path": {ContextDir: t.TempDir(), Tag: okTag},
		"attest":           {ContextDir: t.TempDir(), Tag: okTag, Attest: true, Push: &build.PushGrant{Ref: "r/a:b"}},
	}
	for name, req := range cases {
		if _, err := d.Build(context.Background(), req, nil); !errors.Is(err, build.ErrDriverUnsupported) {
			t.Errorf("%s: want ErrDriverUnsupported, got %v", name, err)
		}
	}
	if _, err := d.BuildRailpack(context.Background(), build.RailpackRequest{}, nil); !errors.Is(err, build.ErrDriverUnsupported) {
		t.Errorf("railpack: got %v", err)
	}
	bp := build.Request{ContextDir: t.TempDir(), Tag: okTag, Network: build.NetworkBlockPrivate, Push: &build.PushGrant{Ref: "r/a:b"}}
	if _, err := d.Build(context.Background(), bp, nil); !errors.Is(err, build.ErrNetworkUnenforceable) {
		t.Errorf("block-private: got %v", err)
	}
}

func TestFailureKeepsOutputTail(t *testing.T) {
	install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	_, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: failTag}, nil)
	if err == nil || !strings.Contains(err.Error(), "error building at STEP RUN false") {
		t.Fatalf("want failure with output tail, got %v", err)
	}
}

func TestCancelKillsStubbornGroup(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		_, err := d.Build(ctx, build.Request{ContextDir: t.TempDir(), Tag: stubbornTag}, func(build.ProgressEvent) {
			select {
			case first <- struct{}{}:
			default:
			}
		})
		done <- err
	}()
	<-first
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want canceled, got %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Build did not return after cancel")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(read(t, dir, "child.pid")))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(pid) {
		t.Fatalf("grandchild %d survived cancel", pid)
	}
}

func TestVersionGate(t *testing.T) {
	cases := map[string]bool{"buildah version 1.37.0 (x)": true, "buildah version 1.24.0": true, "buildah version 1.23.9": false, "buildah version 2.0.0": true}
	for out, want := range cases {
		got, err := buildahdriver.AtLeast(out, buildahdriver.MinVersion)
		if err != nil || got != want {
			t.Errorf("%q: got %v %v, want %v", out, got, err, want)
		}
	}
}

func TestSolveRemoteStreamsDockerArchive(t *testing.T) {
	dir := install(t)
	d := newDriver(t, buildahdriver.Config{})
	var out bytes.Buffer
	res, err := d.SolveRemote(context.Background(), build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: t.TempDir(), Tag: okTag, Platform: "linux/amd64"}, &out, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "TARBYTES" || res.Tag != okTag {
		t.Fatalf("out %q res %+v", out.String(), res)
	}
	if got := strings.TrimSpace(read(t, dir, "archive.dest")); !strings.HasSuffix(got, "image.tar:"+okTag) {
		t.Fatalf("archive destination %q", got)
	}
	if !strings.Contains(read(t, dir, "argv.log"), "--platform linux/amd64") {
		t.Fatal("platform not passed")
	}
}

func TestRealBuildahOutputFixtureParsesAsCacheHit(t *testing.T) {
	dir := install(t)
	raw, err := os.ReadFile(filepath.Join("testdata", "real_buildah_1_42_cached.txt"))
	if err != nil {
		t.Fatal(err)
	}
	goldenPath := filepath.Join(dir, "golden.txt")
	if err := os.WriteFile(goldenPath, raw, 0o600); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	d := newDriver(t, buildahdriver.Config{DockerDaemon: true})
	var events []build.ProgressEvent
	if _, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: "golden:latest"}, func(ev build.ProgressEvent) { events = append(events, ev) }); err != nil {
		t.Fatal(err)
	}
	if err := drivertest.ValidateProgress(events, d.Describe().Capabilities); err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Completed && ev.Stage == "build" && ev.CacheState != build.CacheStateHit {
			t.Fatalf("build stage cache state %q, want hit", ev.CacheState)
		}
	}
}

func TestSolveRemoteRefusesWhatItCannotDo(t *testing.T) {
	install(t)
	d := newDriver(t, buildahdriver.Config{})
	for name, req := range map[string]build.RemoteRequest{
		"railpack": {Kind: build.RemoteKindRailpack, ContextDir: t.TempDir(), Tag: okTag},
		"platform": {Kind: build.RemoteKindDockerfile, ContextDir: t.TempDir(), Tag: okTag, Platform: "linux/s390x"},
	} {
		if _, err := d.SolveRemote(context.Background(), req, nil, nil); !errors.Is(err, build.ErrDriverUnsupported) {
			t.Fatalf("%s: err %v", name, err)
		}
	}
}
