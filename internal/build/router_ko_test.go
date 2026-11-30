package build

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type nameDriver struct {
	name        string
	buildCalls  []Request
	railpackReq []RailpackRequest
}

func (d *nameDriver) Build(_ context.Context, req Request, _ func(ProgressEvent)) (*Result, error) {
	d.buildCalls = append(d.buildCalls, req)
	return &Result{Tag: req.Tag}, nil
}

func (d *nameDriver) BuildRailpack(_ context.Context, req RailpackRequest, _ func(ProgressEvent)) (*Result, error) {
	d.railpackReq = append(d.railpackReq, req)
	return nil, errors.New("railpack path taken")
}
func (d *nameDriver) Describe() DriverInfo                    { return DriverInfo{Name: d.name} }
func (d *nameDriver) CacheConfig() CacheConfig                { return CacheConfig{} }
func (d *nameDriver) ImageSize(context.Context, string) int64 { return 0 }

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const goMain = "package main\n\nfunc main() {}\n"

func TestRouter_KoDriverRoutesGoAppsToOwnBuild(t *testing.T) {
	tests := []struct {
		name       string
		driver     string
		files      map[string]string
		wantBuild  bool
		wantTarget string
	}{
		{"ko with root main package", "ko", map[string]string{"go.mod": "module x\n", "main.go": goMain}, true, ""},
		{"ko with a single cmd main", "ko", map[string]string{"go.mod": "module x\n", "cmd/app/main.go": goMain}, true, "cmd/app"},
		{"buildkit keeps railpack", "buildkit", map[string]string{"go.mod": "module x\n", "main.go": goMain}, false, ""},
		{"buildah keeps railpack", "buildah", map[string]string{"go.mod": "module x\n", "main.go": goMain}, false, ""},
		{"ko with a Dockerfile is not rerouted", "ko", map[string]string{"go.mod": "module x\n", "main.go": goMain, "Dockerfile": "FROM scratch\n"}, false, ""},
		{"ko with a node app is not rerouted", "ko", map[string]string{"package.json": "{}"}, false, ""},
		{"ko with a library only", "ko", map[string]string{"go.mod": "module x\n", "lib.go": "package lib\n"}, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := &nameDriver{name: tc.driver}
			r := NewDriverRouter(d, nil, nil)
			_, err := r.BuildRailpack(context.Background(), RailpackRequest{SourceDir: writeTree(t, tc.files), Tag: "app:1"}, nil)
			if tc.wantBuild {
				if err != nil || len(d.buildCalls) != 1 || len(d.railpackReq) != 0 {
					t.Fatalf("want driver Build, err=%v build=%d railpack=%d", err, len(d.buildCalls), len(d.railpackReq))
				}
				if got := d.buildCalls[0]; got.Target != tc.wantTarget || got.DockerfilePath != "" || got.Tag != "app:1" {
					t.Fatalf("bad request %+v", got)
				}
				return
			}
			if len(d.buildCalls) != 0 || len(d.railpackReq) != 1 {
				t.Fatalf("want railpack path, build=%d railpack=%d", len(d.buildCalls), len(d.railpackReq))
			}
		})
	}
}

func TestDriverUnsupportedHintNamesSetting(t *testing.T) {
	if msg := DriverUnsupportedHint(errors.New("x"), "ko"); msg != "" {
		t.Fatalf("a plain error must get no hint, got %q", msg)
	}
	msg := DriverUnsupportedHint(ErrDriverUnsupported, "ko")
	if !strings.Contains(msg, "build.driver") || !strings.Contains(msg, "builds drivers set buildkit") {
		t.Fatalf("hint must name the setting and the switch, got %q", msg)
	}
}

func TestKoGoTargetRefusesHostileTrees(t *testing.T) {
	outside := writeTree(t, map[string]string{"main.go": goMain, "app/main.go": goMain})
	long := "// " + strings.Repeat("x", 128<<10) + "\n" + goMain
	tests := []struct {
		name  string
		files map[string]string
		link  map[string]string
		want  bool
	}{
		{"symlinked main.go", map[string]string{"go.mod": "module x\n"}, map[string]string{"main.go": outside + "/main.go"}, false},
		{"symlinked cmd dir", map[string]string{"go.mod": "module x\n"}, map[string]string{"cmd": outside}, false},
		{"symlinked cmd entry", map[string]string{"go.mod": "module x\n", "cmd/.keep": ""}, map[string]string{"cmd/app": outside + "/app"}, false},
		{"package clause past the read limit", map[string]string{"go.mod": "module x\n", "main.go": long}, nil, false},
		{"generator with go:build ignore", map[string]string{"go.mod": "module x\n", "gen.go": "//go:build ignore\n\npackage main\n"}, nil, false},
		{"real main still found", map[string]string{"go.mod": "module x\n", "main.go": goMain}, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTree(t, tc.files)
			for name, target := range tc.link {
				if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := koGoTarget(context.Background(), dir); ok != tc.want {
				t.Fatalf("koGoTarget ok=%v, want %v", ok, tc.want)
			}
		})
	}
}

func TestKoGoTargetHonorsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := koGoTarget(ctx, writeTree(t, map[string]string{"go.mod": "module x\n", "main.go": goMain})); ok {
		t.Fatal("a cancelled context must not report a target")
	}
}

func TestRouter_KoRedirectOnlyForGoProvider(t *testing.T) {
	for provider, want := range map[string]bool{"": true, "go": true, "node": false, "python": false} {
		d := &nameDriver{name: "ko"}
		r := NewDriverRouter(d, nil, nil)
		dir := writeTree(t, map[string]string{"go.mod": "module x\n", "main.go": goMain})
		_, _ = r.BuildRailpack(context.Background(), RailpackRequest{SourceDir: dir, Tag: "app:1", Provider: provider}, nil)
		if got := len(d.buildCalls) == 1; got != want {
			t.Errorf("provider %q: redirected=%v, want %v", provider, got, want)
		}
	}
	d := &nameDriver{name: "ko"}
	r := NewDriverRouter(d, nil, nil)
	dir := writeTree(t, map[string]string{"go.mod": "module x\n", "main.go": goMain})
	_, _ = r.BuildRailpack(context.Background(), RailpackRequest{SourceDir: dir, Tag: "app:1", Env: map[string]string{"A": "1"}}, nil)
	if len(d.buildCalls) != 0 {
		t.Error("build env cannot reach ko, so the app must stay on the railpack path")
	}
}

func TestRouter_LocalDriversReceiveBuildNetwork(t *testing.T) {
	for _, mode := range []NetworkMode{NetworkBlockPrivate, NetworkNone} {
		SetNetworkResolver(func(context.Context) (string, error) { return string(mode), nil })
		t.Cleanup(func() { SetNetworkResolver(nil) })
		d := &nameDriver{name: "ko"}
		r := NewDriverRouter(d, nil, nil)
		src := writeTree(t, map[string]string{"go.mod": "module x\n", "main.go": goMain})
		if _, err := r.BuildRailpack(context.Background(), RailpackRequest{SourceDir: src, Tag: "app:1"}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Build(context.Background(), Request{ContextDir: src, Tag: "app:2"}, nil); err != nil {
			t.Fatal(err)
		}
		if len(d.buildCalls) != 2 {
			t.Fatalf("%s: build calls = %d, want 2", mode, len(d.buildCalls))
		}
		for _, c := range d.buildCalls {
			if c.Network != mode {
				t.Errorf("%s: driver got network %q, so it cannot refuse", mode, c.Network)
			}
		}
	}
}
