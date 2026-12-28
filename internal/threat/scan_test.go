package threat

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestScanFlagsMinerAndSkipsNormalBusyProcess(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("uptime", "1000.00 1.0\n")
	// utime 90000 ticks over 1000s is 90 percent of a core.
	stat := " S 1 1 1 0 -1 0 0 0 0 0 90000 0 0 0 20 0 1 0 0 0\n"
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	write("10/comm", "xmrig\n")
	write("10/stat", "10 (xmrig)"+stat)
	write("10/cgroup", "0::/system.slice/docker-"+id+".scope\n")
	write("11/comm", "postgres\n")
	write("11/stat", "11 (postgres)"+stat)

	got, err := Scan(root, Rules{CPUPercent: 80, MinRuntime: time.Minute, MinerNames: []string{"xmrig"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ContainerID != id || !slices.Equal(got[0].Reasons, []string{ReasonMinerName, ReasonSustainedCPU}) {
		t.Fatalf("findings = %+v", got)
	}
}
