package hostbaseline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectFirewall(t *testing.T) {
	root := t.TempDir()
	if s := collectFirewall(root); !s.Known || string(s.Data) != `{"files":{}}` {
		t.Fatalf("no rule files = %v %s, want known and empty", s.Known, s.Data)
	}
	writeFixture(t, root, "etc/ufw/user.rules", "-A ufw-user-input -p tcp --dport 22 -j ACCEPT\n")
	writeFixture(t, root, "etc/iptables/rules.v4", "# Generated on Mon\n:INPUT ACCEPT [12:340]\n-A INPUT -j ACCEPT\n")
	first := collectFirewall(root)
	if !first.Known || !strings.Contains(string(first.Data), "etc/ufw/user.rules") || strings.Contains(string(first.Data), "ACCEPT") {
		t.Fatalf("firewall = %v %s", first.Known, first.Data)
	}

	writeFixture(t, root, "etc/iptables/rules.v4", "# Generated on Tue\n:INPUT ACCEPT [99:1000]\n-A INPUT -j ACCEPT\n")
	if again := collectFirewall(root); string(again.Data) != string(first.Data) {
		t.Errorf("a resave with new counters counted as a change: %s", again.Data)
	}
	writeFixture(t, root, "etc/iptables/rules.v4", ":INPUT DROP [0:0]\n-A INPUT -j ACCEPT\n")
	if changed := collectFirewall(root); string(changed.Data) == string(first.Data) {
		t.Error("a policy change did not change the section")
	}

	// A directory where a file belongs fails to read even when the tests run as root.
	if err := os.MkdirAll(filepath.Join(root, "etc/nftables.conf"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if s := collectFirewall(root); s.Known {
		t.Errorf("unreadable rules = %s, want unknown", s.Data)
	}
}
