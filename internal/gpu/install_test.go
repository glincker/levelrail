package gpu

import (
	"context"
	"os"
	"strings"
	"testing"
)

type fakeSetup struct {
	fingerprint string
	release     string
	ran         []string
	written     []string
}

func (f *fakeSetup) Run(_ context.Context, _ []byte, name string, args ...string) (string, error) {
	f.ran = append(f.ran, name+" "+strings.Join(args, " "))
	if args[0] == "--dearmor" {
		return "ring", nil
	}
	out := ""
	for _, fp := range strings.Fields(f.fingerprint) {
		out += "pub:-:4096:1:X:\nfpr:::::::::" + fp + ":\nsub:-:4096:1:Y:\nfpr:::::::::SUBKEY:\n"
	}
	return out, nil
}

func (f *fakeSetup) ReadFile(name string) ([]byte, error) {
	if name == "/etc/os-release" {
		return []byte(f.release), nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeSetup) WriteFile(name string, _ []byte) error {
	f.written = append(f.written, name)
	return nil
}

func (f *fakeSetup) FetchKey(context.Context) ([]byte, error) { return []byte("key"), nil }

func TestInstallToolkitRefusesAnotherKey(t *testing.T) {
	install := func(fingerprints string) (*fakeSetup, error) {
		h := &fakeSetup{fingerprint: fingerprints}
		return h, InstallToolkit(context.Background(), h, func(string) {}, func(context.Context) (bool, error) { return true, nil })
	}
	for _, served := range []string{"DEADBEEF", ToolkitSigningFingerprint + " DEADBEEF", "DEADBEEF " + ToolkitSigningFingerprint, ""} {
		if h, err := install(served); err == nil || len(h.written) != 0 {
			t.Errorf("%q: err %v, wrote %v", served, err, h.written)
		}
	}
	if h, err := install(ToolkitSigningFingerprint); err != nil || len(h.written) != 2 {
		t.Errorf("pinned key alone: err %v, wrote %v", err, h.written)
	}
}

func TestPlanSetupDistro(t *testing.T) {
	for release, want := range map[string]bool{"ID=ubuntu\n": true, "ID=debian\n": true, "ID=\"fedora\"\n": false} {
		if got := PlanSetup(&fakeSetup{release: release}, false); got.Supported != want {
			t.Errorf("%q: %+v", release, got)
		}
	}
}
