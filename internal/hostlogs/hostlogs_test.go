package hostlogs

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLogrotateCopytruncate(t *testing.T) {
	const docker = "/var/lib/docker/containers/*/*.log"
	tests := map[string]struct {
		files map[string]string
		want  Status
	}{
		"no logrotate dir":  {nil, Unknown},
		"clean":             {map[string]string{"syslog": "/var/log/syslog {\n copytruncate\n}\n"}, OK},
		"external rule":     {map[string]string{"docker": docker + " {\n daily\n copytruncate\n}\n"}, Warn},
		"path on own lines": {map[string]string{"docker": docker + "\n{\n copytruncate\n}\n"}, Warn},
		"commented out":     {map[string]string{"docker": docker + " {\n # copytruncate\n daily\n}\n"}, OK},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for f, body := range tt.files {
				write(t, filepath.Join(root, "etc/logrotate.d", f), body)
			}
			if got := (Probe{Root: root, GOOS: "linux"}).LogrotateConflict(); got.Status != tt.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
	if got := (Probe{GOOS: "darwin"}).LogrotateConflict(); got.Status != Unknown {
		t.Fatalf("non linux = %+v", got)
	}
}

func TestStaleFollowers(t *testing.T) {
	// A process line is: pid, parent pid, start time in ticks since boot, command.
	proc := func(t *testing.T, root, pid, ppid string, startSec int, args string) {
		t.Helper()
		stat := pid + " (a b) S " + ppid
		for i := 5; i < 22; i++ {
			stat += " 0"
		}
		stat += " " + strconv.Itoa(startSec*clockTicks) + " 0"
		write(t, filepath.Join(root, "proc", pid, "stat"), stat)
		write(t, filepath.Join(root, "proc", pid, "cmdline"), args)
	}
	root := t.TempDir()
	probe := Probe{Root: root, GOOS: "linux", SelfPID: 50}
	if got := probe.StaleFollowers(time.Hour); got.Status != Unknown {
		t.Fatalf("no proc = %+v", got)
	}
	write(t, filepath.Join(root, "proc/uptime"), "100000.0 1.0\n")
	proc(t, root, "1", "0", 0, "init\x00")
	proc(t, root, "10", "1", 99900, "docker\x00logs\x00--tail\x0010\x00x\x00")
	proc(t, root, "11", "50", 10, "docker\x00logs\x00-f\x00x\x00")
	proc(t, root, "12", "1", 10, "docker\x00ps\x00")
	if got := probe.StaleFollowers(time.Hour); got.Status != OK {
		t.Fatalf("got %+v", got)
	}
	proc(t, root, "13", "1", 10, "/usr/bin/docker\x00compose\x00-p\x00a\x00logs\x00--tail\x005\x00")
	if got := probe.StaleFollowers(time.Hour); got.Status != Warn || len(got.Items) != 1 {
		t.Fatalf("got %+v", got)
	}
}
