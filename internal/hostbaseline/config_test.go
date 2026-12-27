package hostbaseline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestCollectConfigSections(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, sshdConfigPath, "PermitRootLogin no\n")
	writeFixture(t, root, sshdDropInDir+"/10-cloud.conf", "PasswordAuthentication yes\n")
	writeFixture(t, root, sshdDropInDir+"/10-cloud.conf.bak", "old\n")
	writeFixture(t, root, dockerDaemonPath, `{"proxies":{"http-proxy":"http://u:hunter2@proxy"}}`)

	sshd := collectSSHD(root)
	got := string(sshd.Data)
	if !sshd.Known || !strings.Contains(got, sshdConfigPath) || !strings.Contains(got, "10-cloud.conf") {
		t.Fatalf("sshd = %v %s", sshd.Known, got)
	}
	if strings.Contains(got, ".bak") || strings.Contains(got, "PermitRootLogin") {
		t.Errorf("sshd data holds a backup or contents: %s", got)
	}
	docker := collectDockerDaemon(root)
	if !docker.Known || !strings.Contains(string(docker.Data), dockerDaemonPath) || strings.Contains(string(docker.Data), "hunter2") {
		t.Fatalf("docker = %v %s", docker.Known, docker.Data)
	}

	writeFixture(t, root, sshdDropInDir+"/10-cloud.conf", "PasswordAuthentication no\n")
	if after := collectSSHD(root); string(after.Data) == got {
		t.Error("an edited drop-in did not change the section")
	}
}

func TestCollectConfigSectionsAbsentAndUnreadable(t *testing.T) {
	root := t.TempDir()
	if s := collectDockerDaemon(root); !s.Known || string(s.Data) != `{"files":{}}` {
		t.Errorf("absent daemon.json = %v %s, want known and empty", s.Known, s.Data)
	}
	// A directory where a file belongs fails to read even when the tests run as root.
	for _, name := range []string{dockerDaemonPath, sshdDropInDir + "/bad.conf"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if s := collectDockerDaemon(root); s.Known || s.Data != nil {
		t.Errorf("unreadable daemon.json = %v %s, want unknown", s.Known, s.Data)
	}
	if s := collectSSHD(root); s.Known {
		t.Errorf("unreadable drop-in = %s, want unknown", s.Data)
	}
}
