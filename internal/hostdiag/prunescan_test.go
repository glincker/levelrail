package hostdiag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeHost(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestPruneScanRedactsLine(t *testing.T) {
	root := writeHost(t, map[string]string{
		"etc/crontab":                            "# docker system prune -af\n0 3 * * * root TOKEN=s3cret /usr/bin/docker system prune -af --filter label=hunter2 >> /var/log/x\n",
		"etc/cron.d/images":                      "0 4 * * * root docker image prune --all --force; curl -H 'Authorization: s3cret' http://x\n0 5 * * * root docker image prune -f\n",
		"etc/cron.daily/clean":                   "#!/bin/sh\ndocker container prune \\\n  --force\n",
		"etc/systemd/system/tidy.timer":          "[Timer]\nOnCalendar=daily\n",
		"etc/systemd/system/tidy.service":        "[Service]\nEnvironment=P=s3cret\nExecStart=/usr/bin/docker image prune -a\n",
		"etc/systemd/system/unscheduled.service": "[Service]\nExecStart=/usr/bin/docker system prune\n",
	})
	got := ScanPruneSchedules(PruneScanConfig{Root: root, GOOS: "linux"})
	var lines []string
	for _, f := range got.Findings {
		lines = append(lines, f.Path+" = "+f.Command)
	}
	want := []string{
		"/etc/cron.d/images = docker image prune --all --force",
		"/etc/cron.daily/clean = docker container prune --force",
		"/etc/crontab = docker system prune -af",
		"/etc/systemd/system/tidy.service = docker image prune -a",
	}
	if got.Status != PruneScanFound || strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("status %s findings:\n%s", got.Status, strings.Join(lines, "\n"))
	}
	for _, l := range lines {
		if strings.Contains(l, "s3cret") || strings.Contains(l, "hunter2") {
			t.Fatalf("line content leaked: %s", l)
		}
	}
}

func TestPruneScanUnknownIsNeverClean(t *testing.T) {
	outside := writeHost(t, map[string]string{"elsewhere": "docker system prune -a\n"})
	linked := writeHost(t, map[string]string{"etc/crontab": "0 1 * * * root true\n"})
	if err := os.MkdirAll(filepath.Join(linked, "etc/cron.d"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "elsewhere"), filepath.Join(linked, "etc/cron.d/escape")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		cfg  PruneScanConfig
		want string
	}{
		{"clean", PruneScanConfig{Root: writeHost(t, map[string]string{"etc/crontab": "0 1 * * * root true\n"}), GOOS: "linux"}, PruneScanClean},
		{"not linux", PruneScanConfig{Root: t.TempDir(), GOOS: "darwin"}, PruneScanUnknown},
		{"container", PruneScanConfig{Root: writeHost(t, map[string]string{".dockerenv": ""}), GOOS: "linux"}, PruneScanUnknown},
		{"symlink out of the listed paths", PruneScanConfig{Root: linked, GOOS: "linux"}, PruneScanUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ScanPruneSchedules(tt.cfg)
			if got.Status != tt.want || len(got.Findings) != 0 {
				t.Fatalf("scan = %+v, want %s", got, tt.want)
			}
		})
	}
}
