package lima

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	testHome = "/Users/test"
	testData = "/Users/test/Library/Application Support/levelrail"
	testSHA  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func testSettings() Settings {
	s := DefaultSettings()
	s.DashboardPort = 18080
	s.IngressPort = 18088
	return s
}

func testLimits() Limits {
	return DefaultLimits(16384, 8, 0, testHome, testData)
}

func renderMap(t *testing.T, s Settings, ro RenderOptions) (map[string]any, string) {
	t.Helper()
	raw, err := Render(s, testLimits(), ro)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatalf("rendered yaml does not parse: %v", err)
	}
	return m, string(raw)
}

func TestRenderIsolationDefaults(t *testing.T) {
	m, raw := renderMap(t, testSettings(), RenderOptions{})

	if m["plain"] != true {
		t.Error("plain mode must be on without shares")
	}
	if mounts, _ := m["mounts"].([]any); mounts == nil || len(mounts) != 0 {
		t.Errorf("mounts must be an explicit empty list, got %v", m["mounts"])
	}
	if strings.Contains(raw, testHome) || strings.Contains(raw, `location: ~`) {
		t.Error("template must not mention the host home directory")
	}
	if strings.Contains(raw, "hostSocket") || strings.Contains(raw, "guestSocket") {
		t.Error("no docker socket forward allowed")
	}
	if a, _ := m["audio"].(map[string]any); a["device"] != "" {
		t.Errorf("audio device must be empty, got %v", a["device"])
	}
	vz, _ := m["vmOpts"].(map[string]any)["vz"].(map[string]any)
	if r, _ := vz["rosetta"].(map[string]any); r["enabled"] != false {
		t.Error("rosetta must stay off")
	}
	if m["propagateProxyEnv"] != false {
		t.Error("host proxy env must not propagate")
	}
	if m["vmType"] != "vz" {
		t.Errorf("vmType = %v", m["vmType"])
	}

	fw, _ := m["portForwards"].([]any)
	if len(fw) != 4 {
		t.Fatalf("want the two ports on both loopback families, got %d", len(fw))
	}
	// [::1] must precede 127.0.0.1: Lima takes the first rule that matches a guest address.
	wantHost := []int{18080, 18088, 18080, 18088}
	wantIP := []string{"::1", "::1", "127.0.0.1", "127.0.0.1"}
	for i, f := range fw {
		fm := f.(map[string]any)
		if fm["hostIP"] != wantIP[i] || fm["static"] != true || fm["hostPort"] != wantHost[i] || (i < 2) != (fm["guestIP"] == "::1") {
			t.Errorf("forward %d not loopback static: %v", i, fm)
		}
	}
	if wildcard.MatchString(raw) {
		t.Error("no wildcard binds allowed")
	}
}

func TestRenderSharesAreReadOnlyAndKeepAutoForwardOff(t *testing.T) {
	s := testSettings()
	s.Shares = []Share{{HostPath: realDir(t)}}
	m, _ := renderMap(t, s, RenderOptions{})

	mounts := m["mounts"].([]any)
	if len(mounts) != 1 || mounts[0].(map[string]any)["writable"] != false {
		t.Fatalf("share must be read-only: %v", mounts)
	}
	if m["plain"] != false {
		t.Error("shares need non-plain mode")
	}
	var forwards, ignores int
	for _, f := range m["portForwards"].([]any) {
		if f.(map[string]any)["ignore"] == true {
			ignores++
		} else {
			forwards++
		}
	}
	if forwards != 4 || ignores != 1 {
		t.Errorf("want 4 forwards plus one catch-all ignore, got %d and %d", forwards, ignores)
	}
}

func TestRenderDockerSocketIsOptInAndKeepsAutoForwardOff(t *testing.T) {
	s := testSettings()
	s.DockerSocketHostPath = "/Users/test/lima/levelrail/sock/docker.sock"
	m, raw := renderMap(t, s, RenderOptions{})
	if m["plain"] != false || len(m["mounts"].([]any)) != 0 || m["mountType"] != nil {
		t.Errorf("socket needs non-plain mode and no mounts: %v %v", m["plain"], m["mounts"])
	}
	var sockets int
	fw := m["portForwards"].([]any)
	for _, f := range fw {
		fm := f.(map[string]any)
		if fm["guestSocket"] != nil || fm["hostSocket"] != nil {
			sockets++
			// Lima forwards sockets only from non static rules.
			if fm["guestSocket"] != "/var/run/docker.sock" || fm["hostSocket"] != s.DockerSocketHostPath || fm["static"] != nil {
				t.Errorf("socket forward: %v", fm)
			}
		}
	}
	if sockets != 1 || len(fw) != 6 || strings.Contains(raw, "tcp://") {
		t.Fatalf("want one socket, the four loopback forwards and the ignore rule: %v", fw)
	}
	for _, bad := range []string{"relative/sock/docker.sock", "/tmp/docker.sock", "/tmp/{{.Dir}}/sock/docker.sock", "/tmp/a,b/sock/docker.sock", `/tmp/a"b/sock/docker.sock`, "/tmp/" + strings.Repeat("x", 110) + "/sock/docker.sock"} {
		s.DockerSocketHostPath = bad
		if s.Validate(testLimits()) == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// A guest listener on 0.0.0.0 skips a loopback-only ignore rule and would be forwarded to the Mac.
func TestRenderIgnoreRuleCoversGuestWildcards(t *testing.T) {
	s := testSettings()
	s.Shares = []Share{{HostPath: realDir(t)}}
	m, _ := renderMap(t, s, RenderOptions{})
	fw := m["portForwards"].([]any)
	last := fw[len(fw)-1].(map[string]any)
	if last["ignore"] != true || last["guestIP"] != "0.0.0.0" || last["guestIPMustBeZero"] != false {
		t.Errorf("ignore rule: %v", last)
	}
}

func TestRenderImagePinAndOverride(t *testing.T) {
	m, _ := renderMap(t, testSettings(), RenderOptions{})
	imgs := m["images"].([]any)
	if len(imgs) != 2 {
		t.Fatalf("images = %d", len(imgs))
	}
	for _, i := range imgs {
		d, _ := i.(map[string]any)["digest"].(string)
		if !strings.HasPrefix(d, "sha256:") || len(d) != len("sha256:")+64 {
			t.Errorf("image digest not pinned: %q", d)
		}
	}
	m, _ = renderMap(t, testSettings(), RenderOptions{Arch: "x86_64", ImageSHA256Override: testSHA})
	imgs = m["images"].([]any)
	if imgs[1].(map[string]any)["digest"] != "sha256:"+testSHA {
		t.Error("override must apply to the chosen arch")
	}
	if imgs[0].(map[string]any)["digest"] == "sha256:"+testSHA {
		t.Error("override must not touch the other arch")
	}
	if _, err := Render(testSettings(), testLimits(), RenderOptions{ImageSHA256Override: "xyz"}); err == nil {
		t.Error("bad override digest must be rejected")
	}
}

func TestProvisionContainsFirewallAndOrder(t *testing.T) {
	_, raw := renderMap(t, testSettings(), RenderOptions{})
	for _, want := range []string{"ip daddr 192.168.5.2 drop", "192.168.0.0/16", "10.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "\"ip\": \"127.0.0.1\""} {
		if !strings.Contains(raw, want) {
			t.Errorf("rendered template lacks %q", want)
		}
	}
	fw := strings.Index(raw, "systemctl restart lr-isolation.service")
	dk := strings.Index(raw, "install -y --no-install-recommends docker.io")
	if fw < 0 || dk < 0 || fw > dk {
		t.Error("firewall unit must be enabled before Docker is installed")
	}
}

func TestSidecarSlot(t *testing.T) {
	s := testSettings()
	s.Sidecar.BinaryPath = "/usr/local/bin/levelrail"
	s.Sidecar.UnitName = "levelrail.service"
	s.Sidecar.UnitContent = "[Service]\nExecStart=/usr/local/bin/levelrail\n"
	_, raw := renderMap(t, s, RenderOptions{})
	if !strings.Contains(raw, "systemctl enable --now levelrail.service") {
		t.Error("sidecar unit not enabled")
	}
	s.Sidecar.UnitName = "bad name.service"
	if _, err := Render(s, testLimits(), RenderOptions{}); err == nil {
		t.Error("bad unit name must be rejected")
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(*Settings){
		"memory below floor":     func(s *Settings) { s.MemoryMiB = 1024 },
		"memory above cap":       func(s *Settings) { s.MemoryMiB = 9000 },
		"zero cpus":              func(s *Settings) { s.CPUs = 0 },
		"too many cpus":          func(s *Settings) { s.CPUs = 64 },
		"disk too small":         func(s *Settings) { s.DiskGiB = 2 },
		"disk too large":         func(s *Settings) { s.DiskGiB = 100000 },
		"unset host port":        func(s *Settings) { s.DashboardPort = 0 },
		"privileged host port":   func(s *Settings) { s.IngressPort = 80 },
		"same host ports":        func(s *Settings) { s.IngressPort = s.DashboardPort },
		"writable-looking home":  func(s *Settings) { s.Shares = []Share{{HostPath: testHome}} },
		"parent of home":         func(s *Settings) { s.Shares = []Share{{HostPath: "/Users"}} },
		"root":                   func(s *Settings) { s.Shares = []Share{{HostPath: "/"}} },
		"data dir":               func(s *Settings) { s.Shares = []Share{{HostPath: testData}} },
		"inside data dir":        func(s *Settings) { s.Shares = []Share{{HostPath: testData + "/vm"}} },
		"ssh dir":                func(s *Settings) { s.Shares = []Share{{HostPath: testHome + "/.ssh"}} },
		"relative path":          func(s *Settings) { s.Shares = []Share{{HostPath: "notes"}} },
		"guest path off /mnt":    func(s *Settings) { s.Shares = []Share{{HostPath: testHome + "/x", GuestPath: "/etc"}} },
		"public lan docker pool": func(s *Settings) { s.Guest.DockerPool = "10.0.0.0/8" },
		"wildcard publish ip":    func(s *Settings) { s.Guest.PublishIP = "0.0.0.0" },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			s := testSettings()
			mut(&s)
			if err := s.Validate(testLimits()); err == nil {
				t.Errorf("expected rejection")
			}
		})
	}
	if err := testSettings().Validate(testLimits()); err != nil {
		t.Errorf("defaults must validate: %v", err)
	}
	tiny := DefaultLimits(2048, 4, 50, testHome, testData)
	if err := testSettings().Validate(tiny); err == nil {
		t.Error("a host too small for the floor must be rejected")
	}
}

func TestLimaValidate(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	bin, err := exec.LookPath("limactl")
	if err != nil {
		t.Skip("limactl not installed")
	}
	for name, s := range map[string]Settings{"plain": testSettings(), "shares": func() Settings {
		s := testSettings()
		s.Shares = []Share{{HostPath: realDir(t)}}
		return s
	}(), "docker": func() Settings {
		s := testSettings()
		s.DockerSocketHostPath = "/tmp/lr/sock/docker.sock"
		return s
	}()} {
		raw, err := Render(s, testLimits(), RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		f := filepath.Join(dir, "lr.yaml")
		if err := os.WriteFile(f, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "validate", f) //nolint:gosec // fixed binary from LookPath, temp file arg
		cmd.Env = append(os.Environ(), "LIMA_HOME="+filepath.Join(dir, "home"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: limactl validate: %v\n%s", name, err, out)
		}
	}
}

// Matches a bare 0.0.0.0 but not 10.0.0.0/8.
var wildcard = regexp.MustCompile(`(^|[^0-9.])0\.0\.0\.0`)

func TestRenderForwardOrderAndSSHDefaults(t *testing.T) {
	s := testSettings()
	s.Shares = []Share{{HostPath: realDir(t)}}
	m, _ := renderMap(t, s, RenderOptions{})
	fw := m["portForwards"].([]any)
	if len(fw) != 5 {
		t.Fatalf("want 5 forward entries, got %d", len(fw))
	}
	last := fw[4].(map[string]any)
	rng, _ := last["guestPortRange"].([]any)
	if last["ignore"] != true || len(rng) != 2 || rng[0] != 1 || rng[1] != 65535 {
		t.Errorf("catch-all ignore must come last with [1,65535]: %v", last)
	}
	ssh := m["ssh"].(map[string]any)
	for _, k := range []string{"forwardAgent", "forwardX11", "loadDotSSHPubKeys"} {
		if v, ok := ssh[k]; !ok || v != false {
			t.Errorf("ssh.%s must be explicitly false, got %v", k, v)
		}
	}
}

func TestRenderGuestRelaysIPv6Loopback(t *testing.T) {
	_, raw := renderMap(t, testSettings(), RenderOptions{})
	for _, want := range []string{"ListenStream=[::1]:8080", "ListenStream=[::1]:80", "systemd-socket-proxyd 127.0.0.1:8080", "systemctl restart lr-loopback6-80.socket"} {
		if !strings.Contains(raw, want) {
			t.Errorf("provision lacks %q", want)
		}
	}
}

func TestCheckHome(t *testing.T) {
	dir := t.TempDir()
	if err := CheckHome(dir); err != nil {
		t.Fatalf("clean home rejected: %v", err)
	}
	// Lima writes networks.yaml and the user key itself, so those are fine.
	cfg := filepath.Join(dir, "_config")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "networks.yaml"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckHome(dir); err != nil {
		t.Fatalf("networks.yaml must be allowed: %v", err)
	}
	for _, name := range []string{"override.yaml", "default.yaml", "Override.YAML"} {
		p := filepath.Join(cfg, name)
		if err := os.WriteFile(p, []byte("plain: false\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CheckHome(dir); err == nil {
			t.Errorf("%s must be refused", name)
		}
		_ = os.Remove(p)
	}
	if err := CheckHome(""); err == nil {
		t.Error("empty home must be refused")
	}
}

func TestShareRejectsSymlinksCaseAndDotfiles(t *testing.T) {
	root := realDir(t)
	home := filepath.Join(root, "home")
	data := filepath.Join(root, "data")
	for _, d := range []string{filepath.Join(home, ".ssh"), filepath.Join(home, "Library", "Keychains"), filepath.Join(home, ".hidden"), filepath.Join(home, "ok"), data, filepath.Join(root, "outside")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	l := DefaultLimits(16384, 8, 0, home, data)
	link := filepath.Join(root, "outside", "innocent")
	if err := os.Symlink(filepath.Join(home, ".ssh"), link); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"symlink to ssh":     link,
		"library":            filepath.Join(home, "Library", "Keychains"),
		"top level dotdir":   filepath.Join(home, ".hidden"),
		"home itself":        home,
		"parent of home":     root,
		"data dir":           data,
		"mixed case ssh":     filepath.Join(home, ".SSH"),
		"mixed case library": filepath.Join(home, "LIBRARY"),
	}
	for name, p := range cases {
		if err := (Share{HostPath: p}).validate(l); err == nil {
			t.Errorf("%s: %s must be rejected", name, p)
		}
	}
	if err := (Share{HostPath: filepath.Join(home, "ok")}).validate(l); err != nil {
		t.Errorf("plain folder rejected: %v", err)
	}
	if err := (Share{HostPath: filepath.Join(home, "ok") + "/"}).validate(l); err == nil {
		t.Error("trailing slash path must be rejected as not clean")
	}
}

// realDir is an existing folder with no symlink in its path, as shares require.
func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestShareFailsClosed(t *testing.T) {
	root := realDir(t)
	home := filepath.Join(root, "home")
	data := filepath.Join(home, "Library", "Application Support", "Levelrail", "vm")
	ok, linked := filepath.Join(home, "ok"), filepath.Join(home, "dotfiles", "secrets")
	for _, d := range []string{data, ok, linked, filepath.Join(root, "disk", ".ssh")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{filepath.Join(home, ".secrets"): linked, filepath.Join(home, "alias"): ok} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	l := DefaultLimits(16384, 8, 0, home, data)
	for _, p := range []string{
		"/", "/etc", "/private", "/System/Volumes/Data", "/Library/Keychains", "/Volumes", "/Volumes/Backup",
		home, data, filepath.Dir(data), file, filepath.Join(home, "missing"), filepath.Join(home, "alias"),
		linked, filepath.Dir(linked), filepath.Join(root, "disk", ".ssh"), ok + "/{{.Home}}",
	} {
		if err := (Share{HostPath: p}).validate(l); err == nil {
			t.Errorf("%s must be rejected", p)
		}
	}
	for _, g := range []string{"/mnt/lima-cidata", "/mnt/shares", "/mnt/shares/a/b", "/mnt/shares/..", "/mnt/shares/a b"} {
		if err := (Share{HostPath: ok, GuestPath: g}).validate(l); err == nil {
			t.Errorf("guest path %s must be rejected", g)
		}
	}
	if err := (Share{HostPath: ok}).validate(Limits{}); err == nil {
		t.Error("unknown home and data dirs must reject")
	}
	s := testSettings()
	s.Shares = []Share{{HostPath: ok}, {HostPath: ok, GuestPath: "/mnt/shares/again"}}
	if err := s.Validate(l); err == nil {
		t.Error("the same folder twice must be rejected")
	}
	s.Shares, s.SharesMax = []Share{{HostPath: ok}}, 0
	l.SharesMax = 0
	if err := s.Validate(l); err == nil {
		t.Error("a zero limit must allow no shares")
	}
}
