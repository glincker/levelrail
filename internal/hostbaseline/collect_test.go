package hostbaseline

import "testing"

func TestCollect(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, passwdPath, "root:x:0:0::/root:/bin/sh\n")
	writeFixture(t, root, groupPath, "root:x:0:\n")
	writeFixture(t, root, sshdConfigPath, "PermitRootLogin no\n")

	got := Collect(root)
	for _, name := range []string{SectionSSHD, SectionDocker, SectionAccounts, SectionSSHKeys, SectionFirewall, SectionCron} {
		if s, ok := got[name]; !ok || !s.Known || len(s.Data) == 0 {
			t.Errorf("section %s = %v %s, want known with data", name, s.Known, s.Data)
		}
	}
	if len(got) != 6 {
		t.Errorf("sections = %d, want 6", len(got))
	}

	empty := Collect(t.TempDir())
	if empty[SectionAccounts].Known || empty[SectionSSHKeys].Known {
		t.Error("a root without passwd must report accounts and keys as unknown")
	}
}
