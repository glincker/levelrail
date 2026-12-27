package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/version"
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
