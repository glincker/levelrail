package hostdiag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hostRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{"/proc/1/comm": "systemd\n", "/etc/os-release": "ID=ubuntu\n"}
	for p, c := range files {
		base[p] = c
	}
	for p, c := range base {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestHardeningSSH(t *testing.T) {
	const inc = "Include /etc/ssh/sshd_config.d/*.conf\n"
	const safe = "PasswordAuthentication no\nKbdInteractiveAuthentication no\n"
	cases := []struct {
		name               string
		files              map[string]string
		password, rootUser string
	}{
		{"defaults", map[string]string{sshMainConfig: ""}, HardeningFail, HardeningPass},
		{"hardened", map[string]string{sshMainConfig: safe + "PermitRootLogin=no\n"}, HardeningPass, HardeningPass},
		{"include wins first", map[string]string{sshMainConfig: inc + safe, "/etc/ssh/sshd_config.d/50.conf": "PasswordAuthentication yes\nPermitRootLogin yes\n"}, HardeningFail, HardeningFail},
		{"match weakens", map[string]string{sshMainConfig: safe + "PermitRootLogin no\nMatch User bob\n PasswordAuthentication yes\n PermitRootLogin yes\n"}, HardeningUnknown, HardeningUnknown},
		{"match all overrides", map[string]string{sshMainConfig: "Match all\n PasswordAuthentication no\n"}, HardeningUnknown, HardeningPass},
		{"match in include", map[string]string{sshMainConfig: inc + safe, "/etc/ssh/sshd_config.d/50.conf": "Match User x\n X11Forwarding no\n"}, HardeningUnknown, HardeningUnknown},
		{"pam prompt", map[string]string{sshMainConfig: "PasswordAuthentication no\nUsePAM yes\n"}, HardeningUnknown, HardeningPass},
		{"auth methods", map[string]string{sshMainConfig: safe + "AuthenticationMethods publickey\n"}, HardeningUnknown, HardeningPass},
		{"include loop", map[string]string{sshMainConfig: "Include sshd_config\n"}, HardeningUnknown, HardeningUnknown},
		{"oversized", map[string]string{sshMainConfig: safe + strings.Repeat("#", maxConfigFile)}, HardeningUnknown, HardeningUnknown},
		{"startup flags", map[string]string{sshMainConfig: safe, "/etc/default/ssh": "SSHD_OPTS=\"-o PasswordAuthentication=yes\"\n"}, HardeningUnknown, HardeningUnknown},
		{"missing", nil, HardeningUnknown, HardeningUnknown},
		{"rhel unset root", map[string]string{sshMainConfig: safe, "/etc/os-release": "ID=\"rocky\"\n"}, HardeningPass, HardeningUnknown},
		{"other distro", map[string]string{sshMainConfig: safe, "/etc/os-release": "ID=alpine\n"}, HardeningUnknown, HardeningUnknown},
		{"container", map[string]string{sshMainConfig: safe, "/.dockerenv": ""}, HardeningUnknown, HardeningUnknown},
	}
	for _, c := range cases {
		r := checkHardening(hostRoot(t, c.files), "linux", false)
		if r.Checks[0].Status != c.password || r.Checks[1].Status != c.rootUser {
			t.Errorf("%s: password=%+v root=%+v", c.name, r.Checks[0], r.Checks[1])
		}
	}
	for _, ch := range checkHardening("/", "darwin", false).Checks {
		if ch.Status != HardeningUnknown {
			t.Errorf("darwin: %+v", ch)
		}
	}
}

func TestHardeningUpdates(t *testing.T) {
	const periodic = "APT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n"
	full := map[string]string{
		"/usr/bin/unattended-upgrade": "", "/etc/apt/apt.conf.d/20auto-upgrades": periodic,
		"/etc/apt/apt.conf.d/50unattended-upgrades": "\"${distro_id}:${distro_codename}-security\";\n",
		timerWants + "apt-daily.timer":              "", timerWants + "apt-daily-upgrade.timer": "",
	}
	check := func(files map[string]string) string {
		return checkHardening(hostRoot(t, files), "linux", false).Checks[2].Status
	}
	if got := check(full); got != HardeningPass {
		t.Errorf("enabled = %s", got)
	}
	if got := check(nil); got != HardeningFail {
		t.Errorf("not installed = %s", got)
	}
	full["/etc/apt/apt.conf.d/99off"] = "APT::Periodic::Unattended-Upgrade \"0\";\n"
	if got := check(full); got != HardeningFail {
		t.Errorf("disabled = %s", got)
	}
	full["/etc/apt/apt.conf.d/99off"] = "APT::Periodic {\n Unattended-Upgrade \"0\";\n};\n"
	if got := check(full); got != HardeningUnknown {
		t.Errorf("block form = %s", got)
	}
}
