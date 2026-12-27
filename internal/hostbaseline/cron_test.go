package hostbaseline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectCron(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, crontabPath, "17 * * * * root run-parts /etc/cron.hourly\n")
	writeFixture(t, root, cronDropIn+"/backup", "0 3 * * * root /usr/local/bin/backup --token hunter2\n")
	writeFixture(t, root, cronDropIn+"/.placeholder", "")

	s := collectCron(root)
	got := string(s.Data)
	if !s.Known || !strings.Contains(got, crontabPath) || !strings.Contains(got, cronDropIn+"/backup") {
		t.Fatalf("cron = %v %s", s.Known, got)
	}
	if strings.Contains(got, "hunter2") || strings.Contains(got, ".placeholder") {
		t.Errorf("cron data holds contents or a hidden file: %s", got)
	}

	// A directory where a file belongs fails to read even when the tests run as root.
	if err := os.Remove(filepath.Join(root, crontabPath)); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, crontabPath), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if after := collectCron(root); after.Known {
		t.Errorf("unreadable crontab = %s, want unknown", after.Data)
	}
}
