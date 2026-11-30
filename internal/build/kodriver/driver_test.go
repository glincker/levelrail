//go:build !windows

package kodriver_test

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
	"github.com/glincker/levelrail/internal/build/drivertest"
	"github.com/glincker/levelrail/internal/build/kodriver"
)

const (
	testToken = "tok-registry-9981" //nolint:gosec // fixture value
	okTag     = "ok:latest"
	failTag   = "fail:latest"
	slowTag   = "slow:latest"
	digest    = "sha256:0000000000000000000000000000000000000000000000000000000000000001"
)

// fakeScript stands in for ko: it picks its behavior from KO_DOCKER_REPO and records argv, env and the working dir in dir.
const fakeScript = `#!/bin/sh
D="%s"
case "$1" in
version) echo "0.17.1"; exit 0;;
esac
echo "$@" >> "$D/argv.log"
pwd > "$D/cwd.seen"
echo "$KO_DOCKER_REPO" > "$D/repo.seen"
echo "$GOCACHE" > "$D/gocache.seen"
[ -n "$DOCKER_CONFIG" ] && cat "$DOCKER_CONFIG/config.json" > "$D/auth.seen" && ls -l "$DOCKER_CONFIG/config.json" | cut -c1-10 > "$D/auth.perm"
env | grep -c 'LR_SECRET' > "$D/leak.count"
echo "$KO_CONFIG_PATH" > "$D/koconfig.seen"
ls -A "$KO_CONFIG_PATH" | wc -l > "$D/koconfig.count"
echo "x$GOFLAGS" > "$D/goflags.seen"
echo "$GOWORK $CGO_ENABLED $GOTOOLCHAIN" > "$D/goenv.seen"
prev=""; refs=""; tarball=""
for a in "$@"; do
  case "$prev" in
  --image-refs) refs="$a";;
  --tarball) tarball="$a";;
  esac
  prev="$a"
done
echo "2025/01/02 03:04:05 Using base cgr.dev/chainguard/static for example.com/app"
case "$KO_DOCKER_REPO" in
fail)
  echo "2025/01/02 03:04:06 Building example.com/app for linux/amd64"
  echo "build error: undefined: x" >&2
  exit 1;;
slow)
  echo "2025/01/02 03:04:06 Building example.com/app for linux/amd64"
  sleep 300 &
  echo $! > "$D/child.pid"
  wait;;
esac
echo "2025/01/02 03:04:06 Building example.com/app for linux/amd64"
if [ -n "$refs" ]; then
  echo "2025/01/02 03:04:07 Publishing $KO_DOCKER_REPO"
  echo "$KO_DOCKER_REPO@%s" > "$refs"
elif [ -n "$tarball" ]; then
  printf 'TARBYTES' > "$tarball"
  echo "2025/01/02 03:04:07 Saving tarball"
else
  echo "2025/01/02 03:04:07 Loading $KO_DOCKER_REPO"
fi
`

func install(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(strings.Replace(fakeScript, "%s", dir, 1), "%s", digest, 1)
	if err := os.WriteFile(filepath.Join(bin, "ko"), []byte(script), 0o700); err != nil { //nolint:gosec // test stub must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LR_SECRET_TEST", "must-not-reach-ko")
	return dir
}

func goContext(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newDriver(t *testing.T, cfg kodriver.Config) *kodriver.Driver {
	t.Helper()
	if cfg.CancelGrace == 0 {
		cfg.CancelGrace = 300 * time.Millisecond
	}
	d, err := kodriver.New(context.Background(), cfg)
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
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	ctx := goContext(t)
	drivertest.Conformance(t, func(*testing.T) drivertest.Subject {
		return drivertest.Subject{
			Driver:      d,
			Request:     build.Request{ContextDir: ctx, Tag: okTag},
			SlowRequest: build.Request{ContextDir: ctx, Tag: slowTag},
			FailRequest: build.Request{ContextDir: ctx, Tag: failTag},
			Working:     d.Running,
		}
	})
	if raw, err := os.ReadFile(filepath.Join(dir, "child.pid")); err == nil { //nolint:gosec // test temp dir
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && alive(pid) {
			t.Fatalf("child %d of a cancelled build is still alive", pid)
		}
	}
}

func TestCapabilitiesAreHonest(t *testing.T) {
	install(t)
	c := newDriver(t, kodriver.Config{}).Describe().Capabilities
	if c.PerStageCache || c.NeedsDaemon || !c.Rootless || !c.Cancel || !c.StageEvents {
		t.Fatalf("capabilities %+v", c)
	}
	if len(c.Platforms) != 2 || c.Platforms[0] != "linux/amd64" {
		t.Fatalf("platforms %v", c.Platforms)
	}
	custom := newDriver(t, kodriver.Config{Platforms: []string{"linux/riscv64"}}).Describe().Capabilities
	if len(custom.Platforms) != 1 || custom.Platforms[0] != "linux/riscv64" {
		t.Fatalf("custom platforms %v", custom.Platforms)
	}
}

func TestMissingBinaryFailsClosedWithKind(t *testing.T) {
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := kodriver.New(context.Background(), kodriver.Config{Binary: "ko-not-installed"})
	if !errors.Is(err, build.ErrDriverUnsupported) || kodriver.KindOf(err) != build.FallbackDriverMissing {
		t.Fatalf("err %v kind %q", err, kodriver.KindOf(err))
	}
}

func TestNotAGoModuleFailsClosedWithKind(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	withDockerfile := goContext(t)
	if err := os.WriteFile(filepath.Join(withDockerfile, "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]build.Request{
		"no go.mod":  {ContextDir: t.TempDir(), Tag: okTag},
		"dockerfile": {ContextDir: withDockerfile, Tag: okTag},
		"named":      {ContextDir: goContext(t), Tag: okTag, DockerfilePath: "/x/Dockerfile"},
	}
	for name, req := range cases {
		_, err := d.Build(context.Background(), req, nil)
		if !errors.Is(err, build.ErrDriverUnsupported) || kodriver.KindOf(err) != build.FallbackNotGoModule {
			t.Errorf("%s: err %v kind %q", name, err, kodriver.KindOf(err))
		}
	}
}

func TestLocalBuildArgvAndEnv(t *testing.T) {
	dir := install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	ctxDir := goContext(t)
	req := build.Request{ContextDir: ctxDir, Tag: "reg.example:5000/app:v2", Target: "cmd/app", NoCache: true}
	if _, err := d.Build(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	argv := read(t, dir, "argv.log")
	for _, want := range []string{"build --bare --sbom=none --platform linux/", "--tags v2", "--local", "-- ./cmd/app"} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv lacks %q: %s", want, argv)
		}
	}
	if got := strings.TrimSpace(read(t, dir, "repo.seen")); got != "reg.example:5000/app" {
		t.Errorf("KO_DOCKER_REPO %q", got)
	}
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(read(t, dir, "cwd.seen"))); got != mustReal(t, ctxDir) {
		t.Errorf("cwd %q, want %q", got, ctxDir)
	}
	if !strings.Contains(read(t, dir, "gocache.seen"), "gocache") {
		t.Error("NoCache did not give the build a private Go cache")
	}
	if strings.TrimSpace(read(t, dir, "leak.count")) != "0" {
		t.Error("a control plane variable reached ko")
	}
}

func mustReal(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPushUsesDockerConfigNotArgv(t *testing.T) {
	dir := install(t)
	d := newDriver(t, kodriver.Config{})
	req := build.Request{ContextDir: goContext(t), Tag: okTag, Push: &build.PushGrant{Ref: "reg.example:5000/app:v1", Token: testToken, Insecure: true}}
	res, err := d.Build(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Digest != digest {
		t.Fatalf("digest %q", res.Digest)
	}
	if argv := read(t, dir, "argv.log"); strings.Contains(argv, testToken) || !strings.Contains(argv, "--insecure-registry") || !strings.Contains(argv, "--tags v1") {
		t.Fatalf("unexpected argv: %s", argv)
	}
	if got := strings.TrimSpace(read(t, dir, "auth.perm")); got != "-rw-------" {
		t.Fatalf("auth file mode %q", got)
	}
	if !strings.Contains(read(t, dir, "auth.seen"), "reg.example:5000") {
		t.Fatal("auth config does not name the registry host")
	}
}

func TestStageEventsValidate(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	var events []build.ProgressEvent
	if _, err := d.Build(context.Background(), build.Request{ContextDir: goContext(t), Tag: okTag}, func(ev build.ProgressEvent) { events = append(events, ev) }); err != nil {
		t.Fatal(err)
	}
	if err := drivertest.ValidateProgress(events, d.Describe().Capabilities); err != nil {
		t.Fatal(err)
	}
}

func TestUnsupportedRequests(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{})
	ctx := goContext(t)
	grant := &build.PushGrant{Ref: "r/a:b"}
	cases := map[string]build.Request{
		"no delivery path": {ContextDir: ctx, Tag: okTag},
		"attest":           {ContextDir: ctx, Tag: okTag, Attest: true, Push: grant},
		"secrets":          {ContextDir: ctx, Tag: okTag, Secrets: map[string][]byte{"a": []byte("b")}, Push: grant},
		"build args":       {ContextDir: ctx, Tag: okTag, BuildArgs: map[string]string{"A": "1"}, Push: grant},
		"network none":     {ContextDir: ctx, Tag: okTag, Network: build.NetworkNone, Push: grant},
		"package escape":   {ContextDir: ctx, Tag: okTag, Target: "../other", Push: grant},
		"package flag":     {ContextDir: ctx, Tag: okTag, Target: "-x", Push: grant},
	}
	for name, req := range cases {
		if _, err := d.Build(context.Background(), req, nil); !errors.Is(err, build.ErrDriverUnsupported) {
			t.Errorf("%s: want ErrDriverUnsupported, got %v", name, err)
		}
	}
	if _, err := d.BuildRailpack(context.Background(), build.RailpackRequest{}, nil); !errors.Is(err, build.ErrDriverUnsupported) {
		t.Errorf("railpack: got %v", err)
	}
	bp := build.Request{ContextDir: ctx, Tag: okTag, Network: build.NetworkBlockPrivate, Push: grant}
	if _, err := d.Build(context.Background(), bp, nil); !errors.Is(err, build.ErrNetworkUnenforceable) {
		t.Errorf("block-private: got %v", err)
	}
}

func TestFailureKeepsOutputTail(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	_, err := d.Build(context.Background(), build.Request{ContextDir: goContext(t), Tag: failTag}, nil)
	if err == nil || !strings.Contains(err.Error(), "undefined: x") {
		t.Fatalf("want failure with output tail, got %v", err)
	}
}

func TestVersionGate(t *testing.T) {
	cases := map[string]bool{"0.17.1": true, "v0.15.0": true, "0.14.9": false, "1.0.0": true}
	for out, want := range cases {
		got, err := kodriver.AtLeast(out, kodriver.MinVersion)
		if err != nil || got != want {
			t.Errorf("%q: got %v %v, want %v", out, got, err, want)
		}
	}
}

func TestSolveRemoteStreamsTarball(t *testing.T) {
	dir := install(t)
	d := newDriver(t, kodriver.Config{})
	var out bytes.Buffer
	res, err := d.SolveRemote(context.Background(), build.RemoteRequest{Kind: build.RemoteKindDockerfile, ContextDir: goContext(t), Tag: okTag, Platform: "linux/arm64"}, &out, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "TARBYTES" || res.Tag != okTag {
		t.Fatalf("out %q res %+v", out.String(), res)
	}
	if argv := read(t, dir, "argv.log"); !strings.Contains(argv, "--platform linux/arm64") || !strings.Contains(argv, "--push=false --tarball") {
		t.Fatalf("argv %s", argv)
	}
}

func TestSolveRemoteRefusesWhatItCannotDo(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{})
	for name, req := range map[string]build.RemoteRequest{
		"railpack": {Kind: build.RemoteKindRailpack, ContextDir: goContext(t), Tag: okTag},
		"platform": {Kind: build.RemoteKindDockerfile, ContextDir: goContext(t), Tag: okTag, Platform: "linux/s390x"},
	} {
		if _, err := d.SolveRemote(context.Background(), req, nil, nil); !errors.Is(err, build.ErrDriverUnsupported) {
			t.Fatalf("%s: err %v", name, err)
		}
	}
}

func TestKoConfigIsPrivateAndGoflagsCleared(t *testing.T) {
	dir := install(t)
	t.Setenv("GOFLAGS", "-toolexec=/tmp/evil")
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	ctxDir := goContext(t)
	if _, err := d.Build(context.Background(), build.Request{ContextDir: ctxDir, Tag: okTag}, nil); err != nil {
		t.Fatal(err)
	}
	seen := strings.TrimSpace(read(t, dir, "koconfig.seen"))
	if seen == "" || strings.HasPrefix(seen, ctxDir) {
		t.Errorf("KO_CONFIG_PATH %q must be a private dir outside the context", seen)
	}
	if got := strings.TrimSpace(read(t, dir, "koconfig.count")); got != "0" {
		t.Errorf("private config dir has %s entries, want it empty", got)
	}
	if got := strings.TrimSpace(read(t, dir, "goflags.seen")); got != "x" {
		t.Errorf("GOFLAGS reached ko as %q", got)
	}
}

func TestContextWithKoYamlIsRefused(t *testing.T) {
	dir := install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	ctxDir := goContext(t)
	if err := os.WriteFile(filepath.Join(ctxDir, ".ko.yaml"), []byte("builds: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := d.Build(context.Background(), build.Request{ContextDir: ctxDir, Tag: okTag}, nil)
	if err == nil || !strings.Contains(err.Error(), ".ko.yaml") {
		t.Fatalf("err = %v, want a clear .ko.yaml refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "argv.log")); statErr == nil {
		t.Error("ko ran despite the refusal")
	}
}

func TestTargetSymlinkedOutsideContextIsRefused(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	ctxDir := goContext(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(ctxDir, "cmd")); err != nil {
		t.Fatal(err)
	}
	_, err := d.Build(context.Background(), build.Request{ContextDir: ctxDir, Tag: okTag, Target: "cmd"}, nil)
	if !errors.Is(err, build.ErrDriverUnsupported) {
		t.Fatalf("want ErrDriverUnsupported, got %v", err)
	}
}

func TestChildEnvPinsGoIsolation(t *testing.T) {
	dir := install(t)
	t.Setenv("GOWORK", "/elsewhere/go.work")
	t.Setenv("CGO_ENABLED", "1")
	t.Setenv("GOTOOLCHAIN", "auto")
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	if _, err := d.Build(context.Background(), build.Request{ContextDir: goContext(t), Tag: okTag}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(read(t, dir, "goenv.seen")); got != "off 0 local" {
		t.Errorf("go env reached ko as %q, want %q", got, "off 0 local")
	}
}

func TestReplaceLeavingContextIsRefused(t *testing.T) {
	install(t)
	d := newDriver(t, kodriver.Config{DockerDaemon: true})
	cases := map[string]struct {
		mod     string
		refused bool
	}{
		"outside single": {"module a\n\nreplace example.com/x => ../x\n", true},
		"outside block":  {"module a\n\nreplace (\n\texample.com/x v1.0.0 => ../../x\n)\n", true},
		"absolute":       {"module a\n\nreplace example.com/x => /opt/x\n", true},
		"inside":         {"module a\n\nreplace example.com/x => ./third_party/x\n", false},
		"module path":    {"module a\n\nreplace example.com/x => example.com/y v1.2.3\n", false},
	}
	for name, tc := range cases {
		ctxDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(ctxDir, "go.mod"), []byte(tc.mod), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := d.Build(context.Background(), build.Request{ContextDir: ctxDir, Tag: okTag}, nil)
		if tc.refused != errors.Is(err, build.ErrDriverUnsupported) {
			t.Errorf("%s: refused=%v err=%v", name, tc.refused, err)
		}
	}
}
