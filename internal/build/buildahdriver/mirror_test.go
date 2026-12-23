package buildahdriver

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

func TestMirrorArgs(t *testing.T) {
	ram, tmp := t.TempDir(), t.TempDir()
	t.Setenv("BUILDAH_ISOLATION", "")
	oldRAM, oldConf := ramDirs, confDirs
	ramDirs, confDirs = func() []string { return []string{ram} }, func() []string { return nil }
	t.Cleanup(func() { ramDirs, confDirs = oldRAM, oldConf })
	t.Setenv("HOME", t.TempDir())
	ctx := registrymirror.WithOverride(context.Background(),
		registrymirror.Mirror{Rules: []string{"docker.io=art.example.com/hub"}},
		func(context.Context, string) (string, string, bool) { return "u", "s3cret", true })

	global, sub, cleanup, err := mirrorArgs(ctx, "", tmp, func(build.ProgressEvent) {})
	if err != nil || len(global) != 2 || len(sub) != 2 {
		t.Fatalf("args = %v %v, err %v", global, sub, err)
	}
	conf, err := os.ReadFile(filepath.Join(global[1], "zz-levelrail-mirror.conf"))
	if err != nil || !strings.Contains(string(conf), `location = "art.example.com/hub"`) {
		t.Fatalf("conf = %q, err %v", conf, err)
	}
	auth, err := os.ReadFile(sub[1])
	if err != nil || !strings.HasPrefix(sub[1], ram) || !strings.Contains(string(auth), `"art.example.com/hub"`) ||
		!strings.Contains(string(auth), base64.StdEncoding.EncodeToString([]byte("u:s3cret"))) {
		t.Fatalf("authfile %s = %q, err %v", sub[1], auth, err)
	}
	if strings.Contains(strings.Join(append(global, sub...), " "), "s3cret") {
		t.Error("password on the command line")
	}
	cleanup()
	if _, err := os.Stat(sub[1]); !os.IsNotExist(err) {
		t.Error("login file left behind")
	}

	if _, sub, _, err := mirrorArgs(ctx, "chroot", t.TempDir(), func(build.ProgressEvent) {}); err != nil || sub != nil {
		t.Errorf("chroot must build without the login, got %v %v", sub, err)
	}
	stale := filepath.Join(ram, loginDirPrefix+strconv.Itoa(os.Getpid())+"-old")
	if err := os.Mkdir(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	sweepLoginDirs()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("stale login dir not swept")
	}
}
