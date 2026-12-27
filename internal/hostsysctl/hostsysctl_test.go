package hostsysctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/hostdiag"
)

func TestSysctlPlanAndApply(t *testing.T) {
	const name = hostdiag.CheckMaxMapCount
	cases := []struct {
		name     string
		live     string
		existing string
		noDir    bool
		wantLive string
		wantFile bool
		wantErr  bool
	}{
		{name: "raises and persists", live: "65530", wantLive: "262144", wantFile: true},
		{name: "never lowers", live: "1048576", wantLive: "1048576"},
		{name: "replaces its own file", live: "65530", existing: marker + name + "=100\n", wantLive: "262144", wantFile: true},
		{name: "leaves a foreign file", live: "65530", existing: name + "=100\n", wantLive: "65530", wantErr: true},
		{name: "undoes on failed write", live: "65530", noDir: true, wantLive: "65530", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := Host{ProcSys: t.TempDir(), Dir: t.TempDir()}
			if c.noDir {
				h.Dir = filepath.Join(h.Dir, "missing")
			}
			if err := os.MkdirAll(filepath.Dir(h.livePath(name)), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(h.livePath(name), []byte(c.live+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.existing != "" {
				if err := os.WriteFile(h.filePath(name), []byte(c.existing), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			changes, err := h.Plan([]Target{{Name: name, Floor: 262144}})
			if err == nil {
				err = h.Apply(changes)
			}
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			live, _ := os.ReadFile(h.livePath(name))
			if got := strings.TrimSpace(string(live)); got != c.wantLive {
				t.Errorf("live = %s, want %s", got, c.wantLive)
			}
			file, _ := os.ReadFile(h.filePath(name))
			if c.wantFile != (string(file) == marker+name+"=262144\n") {
				t.Errorf("file = %q", file)
			}
			if !c.wantFile && string(file) != c.existing {
				t.Errorf("file changed to %q", file)
			}
		})
	}
}

func TestSysctlRefusesOtherSettings(t *testing.T) {
	h := Host{ProcSys: t.TempDir(), Dir: t.TempDir()}
	if _, err := h.Plan([]Target{{Name: "vm.swappiness", Floor: 1}}); err == nil {
		t.Error("plan accepted an unlisted setting")
	}
	if err := h.Apply([]Change{{Name: "kernel.core_pattern", New: 1}}); err == nil {
		t.Error("apply accepted an unlisted setting")
	}
}

func TestSysctlFileSortsAfterSysctlConf(t *testing.T) {
	got := filepath.Base(Host{Dir: "d"}.filePath(hostdiag.CheckMaxMapCount))
	if got <= "99-sysctl.conf" {
		t.Errorf("%s is read before 99-sysctl.conf", got)
	}
}
