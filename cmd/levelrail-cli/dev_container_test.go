package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/version"
)

// fakeEngine answers docker commands by their first matching prefix and records all of them.
type fakeEngine struct {
	calls   []string
	replies map[string]string
	fail    map[string]string
}

func (f *fakeEngine) install(t *testing.T) {
	t.Helper()
	old := devLoginLinkRun
	t.Cleanup(func() { devLoginLinkRun = old })
	devLoginLinkRun = func(_ context.Context, _ string, _, args []string) ([]byte, []byte, error) {
		call := strings.Join(args[2:], " ") // after --host H
		f.calls = append(f.calls, call)
		for prefix, reason := range f.fail {
			if strings.HasPrefix(call, prefix) {
				return nil, []byte(reason), errors.New("exit status 1")
			}
		}
		for prefix, reply := range f.replies {
			if strings.HasPrefix(call, prefix) {
				return []byte(reply + "\n"), nil, nil
			}
		}
		return nil, nil, nil
	}
}

func (f *fakeEngine) called(prefix string) bool {
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

func fakeDockerOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o700); err != nil { //nolint:gosec // must be executable to be found
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func testContainer(t *testing.T) *devContainer {
	t.Helper()
	fakeDockerOnPath(t)
	c, err := newDevContainer("levelrail-cli", t.TempDir(), "/s.sock", devServerImage+":1.2.3", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDevServerFallsBackToTheImage(t *testing.T) {
	fakeDockerOnPath(t)
	pinned := devServerImage + ":" + version.ImageTag(version.Version)
	for _, tc := range []struct {
		name, goos, sock string
		o                devOptions
		env              map[string]string
		image, bin       string
		wantErr          string
	}{
		{name: "mac without a binary", goos: "darwin", image: pinned},
		{name: "windows without a binary", goos: "windows", sock: "npipe:////./pipe/docker_engine", image: pinned},
		{name: "linux keeps asking for a binary", goos: "linux", wantErr: "not found"},
		{name: "a named binary wins", goos: "darwin", o: devOptions{bin: os.Args[0]}, bin: os.Args[0]},
		{name: "a wrong path is an error, not a fallback", goos: "darwin", o: devOptions{bin: "/nope"}, wantErr: "does not exist"},
		{name: "env image", goos: "darwin", env: map[string]string{envDevImage: "local/server:x"}, image: "local/server:x"},
		{name: "image flag", goos: "darwin", o: devOptions{image: "local/server:y"}, image: "local/server:y"},
		{name: "image that is a flag", goos: "darwin", o: devOptions{image: "--privileged"}, wantErr: "not an image reference"},
		{name: "image and binary", goos: "darwin", o: devOptions{image: "a", bin: "b"}, wantErr: "not both"},
		{name: "image on linux", goos: "linux", o: devOptions{image: "a"}, wantErr: "macOS and Windows"},
		{name: "remote engine", goos: "windows", sock: "tcp://10.0.0.5:2376", wantErr: "another machine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sock := tc.sock
			if sock == "" {
				sock = "/s.sock"
			}
			tc.o.dataDir = t.TempDir()
			bin, box, err := devServer("levelrail-cli", tc.o, sock, tc.goos, io.Discard, func(k string) (string, bool) { v, ok := tc.env[k]; return v, ok })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || bin != tc.bin || (box != nil) != (tc.image != "") {
				t.Fatalf("bin=%q box=%v err=%v", bin, box, err)
			}
			if box != nil && box.image != tc.image {
				t.Errorf("image = %q, want %q", box.image, tc.image)
			}
		})
	}
}

func TestDevContainerLeastPrivilege(t *testing.T) {
	c := testContainer(t)
	ports := localmode.Ports{Dashboard: 8080, HTTP: 80, HTTPS: 443}
	server, publisher := c.serverArgs(ports), c.publisherArgs(ports)
	for name, args := range map[string][]string{"server": server, "publisher": publisher} {
		joined := strings.Join(args, " ")
		for _, want := range []string{"--cap-drop ALL", "--security-opt no-new-privileges", "--label " + c.label()} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
		if strings.Contains(joined, "--privileged") || strings.Contains(joined, "PASSWORD") {
			t.Errorf("%s: %s", name, joined)
		}
	}
	pub := strings.Join(publisher, " ")
	if strings.Contains(pub, "docker.sock") || strings.Contains(pub, c.dataVolume()) || strings.Contains(pub, "--cap-add") {
		t.Errorf("the publisher gets more than its sockets: %s", pub)
	}
	published := 0
	for i, a := range publisher {
		if a == "--publish" {
			published++
			if !strings.HasPrefix(publisher[i+1], "127.0.0.1:") {
				t.Errorf("published beyond loopback: %s", publisher[i+1])
			}
		}
	}
	if published != 3 || slices.Contains(server, "--publish") {
		t.Errorf("published %d ports", published)
	}
	for _, a := range server {
		if v, ok := strings.CutPrefix(a, "APP_HTTP_ADDR="); ok && !strings.HasPrefix(v, "127.0.0.1:") {
			t.Errorf("server listens on %s", v)
		}
	}
	if !slices.Contains(server, localmode.EnvPublicHTTPPort+"=80") {
		t.Error("app links would carry the inner port")
	}
}

func TestDevContainerPrepare(t *testing.T) {
	t.Run("pulls a missing image and pins its id", func(t *testing.T) {
		c := testContainer(t)
		f := &fakeEngine{replies: map[string]string{"version": "linux"}, fail: map[string]string{"image inspect": "Error: No such image"}}
		f.install(t)
		inner := devLoginLinkRun
		devLoginLinkRun = func(ctx context.Context, bin string, env, args []string) ([]byte, []byte, error) {
			if args[2] == "pull" {
				f.fail, f.replies["image inspect"] = nil, "sha256:abc"
			}
			return inner(ctx, bin, env, args)
		}
		if err := c.prepare(context.Background(), t.TempDir(), false); err != nil {
			t.Fatal(err)
		}
		if !f.called("pull "+devServerImage+":1.2.3") || c.image != "sha256:abc" {
			t.Errorf("image %q, calls %q", c.image, f.calls)
		}
	})
	t.Run("windows containers", func(t *testing.T) {
		c := testContainer(t)
		(&fakeEngine{replies: map[string]string{"version": "windows"}}).install(t)
		if err := c.prepare(context.Background(), t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "Linux containers") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("data of a binary instance is not hidden", func(t *testing.T) {
		c := testContainer(t)
		f := &fakeEngine{replies: map[string]string{"version": "linux", "image inspect": "sha256:abc"}}
		f.install(t)
		dir := devInstanceDir(t)
		if err := c.prepare(context.Background(), dir, false); err == nil || len(f.calls) != 0 {
			t.Errorf("err = %v, calls %q", err, f.calls)
		}
		if err := c.prepare(context.Background(), dir, true); err != nil {
			t.Errorf("reset: %v", err)
		}
	})
}

func TestDevContainerRemovesOnlyLabelledThings(t *testing.T) {
	c := testContainer(t)
	f := &fakeEngine{replies: map[string]string{"ps --all --quiet --filter label=" + c.label(): "c1\nc2", "volume ls --quiet --filter label=" + c.label(): "v1"}}
	f.install(t)
	if err := c.cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !f.called("rm --force c1 c2") || f.called("network rm") || f.called("volume") {
		t.Errorf("calls %q", f.calls)
	}
	if err := c.removeData(context.Background()); err != nil || !f.called("volume rm v1") {
		t.Errorf("err %v, calls %q", err, f.calls)
	}
	// A volume of our name without our label is somebody else's.
	if err := c.ensureVolume(context.Background(), c.dataVolume()); err == nil {
		t.Error("a foreign volume was accepted")
	}
}

func TestDevContainerFinishMirrorsAReset(t *testing.T) {
	for _, asked := range []bool{true, false} {
		c := testContainer(t)
		f := &fakeEngine{fail: map[string]string{}}
		if !asked {
			f.fail["cp "] = "Error response from daemon: Could not find the file"
		}
		f.install(t)
		dir := t.TempDir()
		if err := c.finish(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		if got := localmode.ResetRequested(dir); got != asked {
			t.Errorf("reset requested = %v, want %v", got, asked)
		}
		if f.called("volume rm") {
			t.Error("finish must never delete data")
		}
	}
}

func TestDevCommandsRunInsideTheContainer(t *testing.T) {
	fakeDockerOnPath(t)
	f := &fakeEngine{replies: map[string]string{
		"exec box " + devServerPath + " login-link":    `{"path":"/login#link=x","email":"a@example.com","expires_in":60}`,
		"exec box " + devServerPath + " recover-admin": "generated password: new-value",
		"exec box " + devServerPath + " setup-token":   "tok",
	}}
	f.install(t)
	dir := t.TempDir()
	if err := localmode.WriteState(localmode.State{PID: os.Getpid(), DataDir: dir, Dashboard: "http://localhost:8080", Container: "box", Engine: "unix:///s", Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for sub, want := range map[string]string{
		"login-link":     "http://localhost:8080/login#link=x",
		"reset-password": "admin_file",
		"status":         "/login#setup=tok",
	} {
		var out, errb bytes.Buffer
		if code := runDev("levelrail-cli", []string{sub, "--json", "--data-dir", dir}, &out, &errb, devTestEnv(t.TempDir())); code != exitOK || !strings.Contains(out.String(), want) {
			t.Errorf("%s: code=%d out=%q err=%q", sub, code, out.String(), errb.String())
		}
	}
}
