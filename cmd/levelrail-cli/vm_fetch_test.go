package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/internal/vmruntime/mirror"
)

func releaseServer(t *testing.T, sum []byte) map[string]string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v9.9.9/levelrail-linux-arm64"):
			_, _ = w.Write([]byte("control-plane"))
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			_, _ = fmt.Fprintf(w, "%x  levelrail-linux-arm64\n", sha256.Sum256(sum))
		case strings.HasSuffix(r.URL.Path, ".sigstore.json"), strings.HasSuffix(r.URL.Path, ".bundle"):
			_, _ = w.Write([]byte("{}"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return map[string]string{envReleaseBaseURL: srv.URL, envInsecureMirror: "1"}
}

func released(t *testing.T) {
	t.Helper()
	old := version.Version
	version.Version = "v9.9.9"
	t.Cleanup(func() { version.Version = old })
}

func signed(context.Context, string, string) (string, error) { return "stub", nil }

func TestVMFetchUpgradeInstallsAndCleansUp(t *testing.T) {
	released(t)
	e, f := runningVM(t)
	f.version = "v9.0.0"
	e.verifyRelease = signed
	env := releaseServer(t, []byte("control-plane"))
	if code, out, errs := runVMCmd(e, env, "upgrade"); code != exitOK || !strings.Contains(out, "Upgraded.") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	if !f.did("copy") {
		t.Fatal("the binary was not copied into the guest")
	}
	entries, err := os.ReadDir(e.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if strings.HasPrefix(d.Name(), "fetch-") {
			t.Fatalf("left %s behind", d.Name())
		}
	}
}

func TestVMFetchUpgradeFailsClosed(t *testing.T) {
	released(t)
	for name, c := range map[string]struct {
		sum    string
		verify func(context.Context, string, string) (string, error)
	}{
		"checksum": {"other", signed},
		"signature": {"control-plane", func(context.Context, string, string) (string, error) {
			return "", errors.New("bad signature")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e, f := runningVM(t)
			f.version = "v9.0.0"
			e.verifyRelease = c.verify
			env := releaseServer(t, []byte(c.sum))
			if code, _, errs := runVMCmd(e, env, "upgrade"); code == exitOK || !strings.Contains(errs, "fetch the control plane") {
				t.Fatalf("code=%d err=%q", code, errs)
			}
			if f.did("copy") || f.did("stop") {
				t.Fatal("the guest was touched")
			}
		})
	}
}

func TestVMFetchDevBuildAsksForBinary(t *testing.T) {
	old := version.Version
	version.Version = "dev"
	t.Cleanup(func() { version.Version = old })
	e, _ := runningVM(t)
	if code, _, errs := runVMCmd(e, nil, "upgrade"); code == exitOK || !strings.Contains(errs, "--control-plane-bin PATH is required") {
		t.Fatalf("code=%d err=%q", code, errs)
	}
}

func TestVMFetchInitKeepsBinaryForResume(t *testing.T) {
	released(t)
	e, _ := testVM(t)
	e.verifyRelease = signed
	env := releaseServer(t, []byte("control-plane"))
	if code, _, errs := runVMCmd(e, env, "init", "--no-start"); code != exitOK {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	s, err := e.load()
	if err != nil {
		t.Fatal(err)
	}
	if savedBinary(s) == "" || s.Setup.ControlPlaneTag != "v9.9.9" {
		t.Fatalf("no tagged binary to resume with: %+v", s.Setup)
	}
	// A newer CLI finishing the setup must record what init fetched, not its own release.
	version.Version = "v10.0.0"
	if code, _, errs := runVMCmd(e, env, "start"); code != exitOK {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	if s, err = e.load(); err != nil || s.ServerVersion != "v9.9.9" {
		t.Fatalf("server version %q %v", s.ServerVersion, err)
	}
}

func TestVMUpgradeGivenBinaryRefusesDowngrade(t *testing.T) {
	for _, c := range []struct{ guest, bin string }{{"v10.0.0", "v9.0.0"}, {"v10.0.0", "-"}, {"", "v9.0.0"}} {
		e, f := runningVM(t)
		f.version, f.binVersion = c.guest, c.bin
		bin := fakeBin(t)
		code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", bin)
		if code == exitOK || !strings.Contains(errs, "--allow-downgrade") || f.did("shell levelrail -- sudo systemctl stop") || f.did("shell levelrail -- sudo install") {
			t.Fatalf("%+v: %d %q %v", c, code, errs, f.calls)
		}
		if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", bin, "--allow-downgrade"); code != exitOK {
			t.Fatalf("%+v: %d %q", c, code, errs)
		}
	}
}

func TestVMFetchStartKeepsBinaryWhenCheckFails(t *testing.T) {
	released(t)
	e, f := runningVM(t)
	f.paths = map[string]string{vmGuestBin: ""}
	code, _, errs := runVMCmd(e, nil, "start")
	if code == exitOK || !strings.Contains(errs, "could not check") || f.did("copy") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMFetchUpgradeRefusesDowngrade(t *testing.T) {
	released(t)
	for _, guestVersion := range []string{"v10.0.0", ""} {
		e, f := runningVM(t)
		f.version = guestVersion
		e.verifyRelease = signed
		env := releaseServer(t, []byte("control-plane"))
		if code, _, errs := runVMCmd(e, env, "upgrade"); code == exitOK || !strings.Contains(errs, "--allow-downgrade") || f.did("copy") {
			t.Fatalf("%q: %d %q", guestVersion, code, errs)
		}
		if code, _, errs := runVMCmd(e, env, "upgrade", "--allow-downgrade"); code != exitOK {
			t.Fatalf("%q: %d %q", guestVersion, code, errs)
		}
	}
}

func TestVMFetchBadMirrorFallsBackToOriginal(t *testing.T) {
	released(t)
	e, _ := runningVM(t)
	e.verifyRelease = signed
	env := releaseServer(t, []byte("control-plane"))
	bad := releaseServer(t, []byte("something else"))
	env[mirror.Env] = bad[envReleaseBaseURL]
	path, cleanup, err := e.fetchControlPlane(context.Background(), "", vmEnvMap(env), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if b, err := os.ReadFile(path); err != nil || string(b) != "control-plane" { //nolint:gosec // test temp file
		t.Fatalf("%q %v", b, err)
	}
}

func TestVMUpgradeVersionInstallsThatRelease(t *testing.T) {
	e, f := runningVM(t)
	f.version = "v9.0.0"
	e.verifyRelease = signed
	env := releaseServer(t, []byte("control-plane"))
	if code, out, errs := runVMCmd(e, env, "upgrade", "--version", "v9.9.9"); code != exitOK || !strings.Contains(out, "Upgraded.") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	if s, err := e.load(); err != nil || s.ServerVersion != "v9.9.9" {
		t.Fatalf("server version %q %v", s.ServerVersion, err)
	}
}

func TestVMUpgradeVersionFailsClosed(t *testing.T) {
	badSignature := func(context.Context, string, string) (string, error) { return "", errors.New("bad signature") }
	for name, c := range map[string]struct {
		guest, tag, want string
		verify           func(context.Context, string, string) (string, error)
	}{
		"bad signature":   {"v9.0.0", "v9.9.9", "bad signature", badSignature},
		"missing release": {"v9.0.0", "v9.9.8", "fetch the control plane v9.9.8", signed},
		"not a tag":       {"v9.0.0", "latest", "not a release tag", signed},
		"downgrade":       {"v10.0.0", "v9.9.9", "--allow-downgrade", signed},
		"pre-release":     {"v9.9.9", "v9.9.9-rc1", "--allow-downgrade", signed},
		"unreadable":      {"", "v9.9.9", "--allow-downgrade", signed},
	} {
		t.Run(name, func(t *testing.T) {
			e, f := runningVM(t)
			f.version = c.guest
			e.verifyRelease = c.verify
			env := releaseServer(t, []byte("control-plane"))
			code, _, errs := runVMCmd(e, env, "upgrade", "--version", c.tag)
			if code == exitOK || !strings.Contains(errs, c.want) {
				t.Fatalf("code=%d err=%q", code, errs)
			}
			if f.did("copy") || f.did("shell levelrail -- sudo systemctl stop") {
				t.Fatal("the guest was touched")
			}
		})
	}
}

func TestTagIdentityAcceptsOnlyThatTag(t *testing.T) {
	re := regexp.MustCompile(tagIdentity("o/r", "v1.2.3"))
	const ref = "https://github.com/o/r/.github/workflows/release.yml@refs/tags/"
	if !re.MatchString(ref + "v1.2.3") {
		t.Fatal("own tag refused")
	}
	for _, other := range []string{"v1.2.4", "v1.2.30", "v1.2.3-rc1"} {
		if re.MatchString(ref + other) {
			t.Fatalf("%s accepted", other)
		}
	}
}
