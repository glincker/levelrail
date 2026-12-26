package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/internal/vmruntime"
)

func releasedCLI(t *testing.T, v string) {
	t.Helper()
	setTestHome(t, t.TempDir())
	old := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = old })
}

func TestVMSkewStatusSuggestsUpgrade(t *testing.T) {
	releasedCLI(t, "v2.1.0")
	for server, want := range map[string]bool{"v2.0.9": true, "v2.1.0": false, "v2.2.0": false, "": false} {
		e, _ := runningVM(t)
		if err := e.setServerVersion(server); err != nil {
			t.Fatal(err)
		}
		_, out, errs := runVMCmd(e, nil, "status", "--json")
		var r vmStatusReport
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%q %q %v", out, errs, err)
		}
		if got := strings.Contains(r.Next, "vm upgrade"); got != want {
			t.Fatalf("%q: next %q", server, r.Next)
		}
	}
}

func TestVMSkewRecordsOnlyKnownReleases(t *testing.T) {
	releasedCLI(t, "v2.1.0")
	e, _ := runningVM(t)
	untagged := filepath.Join(e.dataDir, vmControlPlaneDir, "levelrail-linux-arm64")
	if err := os.MkdirAll(filepath.Dir(untagged), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(untagged, []byte("cp"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		bin     string
		fetched bool
		want    string
	}{{"/x/fetched", true, "v2.1.0"}, {"", false, "v2.1.0"}, {"/x/custom", false, ""}, {"/x/fetched", true, "v2.1.0"}, {untagged, false, ""}} {
		if err := e.noteServerVersion(c.bin, c.fetched); err != nil {
			t.Fatal(err)
		}
		if s, err := e.load(); err != nil || s.ServerVersion != c.want {
			t.Fatalf("%+v: %q %v", c, s.ServerVersion, err)
		}
	}
}

func TestVMSkewExplanationForLocalVM(t *testing.T) {
	releasedCLI(t, "v2.1.0")
	e, _ := runningVM(t)
	old := vmSettingsPath
	vmSettingsPath = func() (string, error) { return e.settingsPath, nil }
	t.Cleanup(func() { vmSettingsPath = old })
	env := func(url string) func(string) (string, bool) {
		return vmEnvMap(map[string]string{"APP_API_URL": url})
	}
	for url, want := range map[string]bool{vmruntime.DashboardURL(18080): true, "https://example.test": false} {
		_, _, next := skewMessage("cli", "2.1.0", "2.0.0", skewNewer, env(url))
		if got := strings.Contains(strings.Join(next, " "), "vm upgrade"); got != want {
			t.Fatalf("%s: %v", url, next)
		}
	}
}

func TestVMSkewSetupKeepsTagOnlyForSameBinary(t *testing.T) {
	bin := fakeBin(t)
	first, err := newSetup(bin, nil, "v2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	// vm recreate passes the kept binary back to init.
	if again, err := newSetup(bin, first, ""); err != nil || again.ControlPlaneTag != "v2.0.0" {
		t.Fatalf("%+v %v", again, err)
	}
	if err := os.WriteFile(bin, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if other, err := newSetup(bin, first, ""); err != nil || other.ControlPlaneTag != "" {
		t.Fatalf("%+v %v", other, err)
	}
}
