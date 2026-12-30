// Package guest holds the files and helpers that run inside the managed VM: the
// egress firewall baseline, the isolation self-check and the provisioning script.
package guest

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

//go:embed files/*
var embedded embed.FS

// Guest paths the host side (status reads, S2 and S4) relies on.
const (
	StatusPath      = "/var/lib/levelrail/isolation-status.json"
	EgressRulesPath = "/etc/levelrail/lr-egress.nft"
	CheckScriptPath = "/usr/local/sbin/lr-isolation-check"
	IsolationUnit   = "lr-isolation.service"
	CheckUnit       = "lr-isolation-check.service"
	RecheckTimer    = "lr-isolation-recheck.timer"
	ClockDropinPath = "/etc/systemd/system/chrony.service.d/10-lr-clock.conf"
	// ClockService is the guest time daemon; restarting it also steps a clock that is already behind.
	ClockService     = "chrony.service"
	recheckUnit      = "lr-isolation-recheck.service"
	socketDropinPath = "/etc/systemd/system/docker.socket.d/50-lr-host-access.conf"
	dockerSockPath   = "/run/docker.sock"
	dockerDaemonPath = "/etc/docker/daemon.json"
	dockerDropinPath = "/etc/systemd/system/docker.service.d/10-lr-isolation.conf"
	maxUnitBytes     = 64 * 1024
	maxPort          = 65535
	unitDir          = "/etc/systemd/system/"
	socketProxy      = "/usr/lib/systemd/systemd-socket-proxyd"
)

// Defaults block: the only place guest network numbers live.
const (
	// The vz user network has no separate resolver: DNS is the gateway itself, port 53 only.
	defaultHostGateway    = "192.168.5.2"
	defaultDockerPool     = "172.28.0.0/14"
	defaultDockerBridge   = "172.28.0.1/16"
	defaultDockerPoolBase = "172.29.0.0/16"
	// One constant for the firewall and the control plane unit so they cannot drift:
	// a /15 beside the bridge and the daemon pool, about 500 app networks.
	DefaultAppNetworkPool  = "172.30.0.0/15"
	defaultPublishIP       = "127.0.0.1"
	defaultLANProbe        = "10.99.98.2"
	defaultProbeTimeoutSec = 2
	// Bounds of the periodic self-check while the Docker socket is open to the host.
	DefaultRecheckSec = 300
	MinRecheckSec     = 60
	MaxRecheckSec     = 3600
)

var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]+\.service$`)

// Options tunes the guest baseline. Zero value is invalid, use DefaultOptions.
type Options struct {
	HostGateway     string   // Lima host address as seen from the guest, always dropped.
	DNSServers      []string // Resolvers that may be reached on port 53 despite the drops.
	DockerPool      string   // The only 172.16/12 slice containers may talk to.
	DockerBridge    string   // docker0 address, inside DockerPool.
	DockerPoolBase  string   // User network pool, inside DockerPool.
	AppNetworkPool  string   // Control plane per-app network block, inside DockerPool and clear of the bridge and pool base.
	PublishIP       string   // Default bind address for published ports.
	LANProbe        string   // Address the self-check expects to be unreachable.
	ProbeTimeoutSec int
	ExpectedShares  int // Read-only host mounts the self-check should find.
	// DockerSocket opens the guest Docker socket to the Lima user and adds the periodic self-check.
	DockerSocket bool
	RecheckSec   int // Seconds between self-checks while DockerSocket is on.
	// HostLabel is the model family of the host, one of HostLabels, or empty.
	HostLabel string
	// LoopbackRelayPorts get a guest [::1] listener relaying to 127.0.0.1, so the host can forward [::1] too.
	LoopbackRelayPorts []int
	// Network is the opt-in access to named private hosts, a proxy and a company CA.
	Network Network
	// PackageMirror replaces the Ubuntu package source. Package signatures are still checked.
	PackageMirror string
}

// DefaultOptions returns the ADR baseline.
func DefaultOptions() Options {
	return Options{
		HostGateway:     defaultHostGateway,
		DNSServers:      []string{defaultHostGateway},
		DockerPool:      defaultDockerPool,
		DockerBridge:    defaultDockerBridge,
		DockerPoolBase:  defaultDockerPoolBase,
		AppNetworkPool:  DefaultAppNetworkPool,
		PublishIP:       defaultPublishIP,
		LANProbe:        defaultLANProbe,
		ProbeTimeoutSec: defaultProbeTimeoutSec,
		RecheckSec:      DefaultRecheckSec,
	}
}

// Sidecar is the control plane slot. S2 and S4 supply the binary and unit; when
// UnitContent is empty the step is skipped.
type Sidecar struct {
	BinaryPath  string // Absolute guest path the unit's ExecStart uses.
	UnitName    string // File name under /etc/systemd/system, ends in .service.
	UnitContent string
}

// File is one guest file to write.
type File struct {
	Path    string
	Mode    string
	Content string
}

// Validate rejects values that could break out of the rendered files.
func (o Options) Validate() error {
	if err := plainIPv4(o.HostGateway); err != nil {
		return fmt.Errorf("host gateway: %w", err)
	}
	if o.PackageMirror != "" {
		if err := CheckPackageMirror(o.PackageMirror); err != nil {
			return err
		}
	}
	if len(o.DNSServers) == 0 {
		return fmt.Errorf("at least one DNS server is required")
	}
	for _, d := range o.DNSServers {
		if err := plainIPv4(d); err != nil {
			return fmt.Errorf("dns server %q is not an IPv4 address", d)
		}
	}
	pool, err := netip.ParsePrefix(o.DockerPool)
	if err != nil || !pool.Addr().Is4() {
		return fmt.Errorf("docker pool %q is not an IPv4 prefix", o.DockerPool)
	}
	private := netip.MustParsePrefix("172.16.0.0/12")
	if !private.Contains(pool.Addr()) || pool.Bits() < private.Bits() {
		return fmt.Errorf("docker pool %q must sit inside %s", o.DockerPool, private)
	}
	for name, v := range map[string]string{"bridge": o.DockerBridge, "pool base": o.DockerPoolBase} {
		p, err := netip.ParsePrefix(v)
		if err != nil || !p.Addr().Is4() || p.Addr().Zone() != "" || !pool.Contains(p.Addr()) {
			return fmt.Errorf("docker %s %q must sit inside %s", name, v, o.DockerPool)
		}
	}
	app, err := netip.ParsePrefix(o.AppNetworkPool)
	if err != nil || !app.Addr().Is4() || app.Addr().Zone() != "" || app.Masked() != app || !pool.Contains(app.Addr()) || app.Bits() < pool.Bits() {
		return fmt.Errorf("app network pool %q must be an IPv4 prefix inside %s", o.AppNetworkPool, o.DockerPool)
	}
	for name, v := range map[string]string{"bridge": o.DockerBridge, "pool base": o.DockerPoolBase} {
		if p := netip.MustParsePrefix(v); app.Overlaps(p.Masked()) {
			return fmt.Errorf("app network pool %q overlaps the docker %s %q", o.AppNetworkPool, name, v)
		}
	}
	if a, err := netip.ParseAddr(o.PublishIP); err != nil || !a.Is4() || a.Zone() != "" || !a.IsLoopback() {
		return fmt.Errorf("publish ip %q must be a plain IPv4 loopback address", o.PublishIP)
	}
	if err := plainIPv4(o.LANProbe); err != nil {
		return fmt.Errorf("lan probe: %w", err)
	}
	// The self-check builds a throwaway listener here, behind 10.99.98.1.
	if lan := netip.MustParseAddr(o.LANProbe); !netip.MustParsePrefix("10.99.98.0/24").Contains(lan) || lan.As4()[3] <= 1 || lan.As4()[3] == 255 {
		return fmt.Errorf("lan probe %q must be a host address in 10.99.98.0/24 above .1", o.LANProbe)
	}
	if o.ProbeTimeoutSec < 1 {
		return fmt.Errorf("probe timeout must be at least 1 second")
	}
	for _, p := range o.LoopbackRelayPorts {
		if p < 1 || p > maxPort {
			return fmt.Errorf("loopback relay port %d out of range", p)
		}
	}
	if o.DockerSocket && (o.RecheckSec < MinRecheckSec || o.RecheckSec > MaxRecheckSec) {
		return fmt.Errorf("isolation recheck interval %d outside %d to %d seconds", o.RecheckSec, MinRecheckSec, MaxRecheckSec)
	}
	if o.HostLabel != "" && !slices.Contains(HostLabels, o.HostLabel) {
		return fmt.Errorf("host label %q is not a known model family", o.HostLabel)
	}
	if o.ExpectedShares < 0 {
		return fmt.Errorf("expected shares must not be negative")
	}
	return o.validateNetwork()
}

// plainIPv4 rejects IPv6 and zoned values: a zone is free text that would reach
// root shell and nft files unescaped.
func plainIPv4(v string) error {
	a, err := netip.ParseAddr(v)
	if err != nil {
		return err
	}
	if !a.Is4() || a.Zone() != "" {
		return fmt.Errorf("%q must be a plain IPv4 address", v)
	}
	return nil
}

// Validate checks the sidecar slot.
func (s Sidecar) Validate() error {
	if s.UnitContent == "" && s.BinaryPath == "" && s.UnitName == "" {
		return nil
	}
	if !unitNameRe.MatchString(s.UnitName) {
		return fmt.Errorf("sidecar unit name %q is invalid", s.UnitName)
	}
	if !strings.HasPrefix(s.BinaryPath, "/") || strings.ContainsAny(s.BinaryPath, " \t\r\n'\"$`\\") {
		return fmt.Errorf("sidecar binary path %q must be absolute with no spaces or quoting", s.BinaryPath)
	}
	if len(s.UnitContent) > maxUnitBytes {
		return fmt.Errorf("sidecar unit is larger than %d bytes", maxUnitBytes)
	}
	return nil
}

type templateData struct {
	Options
	StatusPath string
}

func render(name string, o Options) (string, error) {
	raw, err := embedded.ReadFile("files/" + name)
	if err != nil {
		return "", err
	}
	t, err := template.New(name).Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, templateData{Options: o, StatusPath: StatusPath}); err != nil {
		return "", fmt.Errorf("render %s: %w", name, err)
	}
	return buf.String(), nil
}

func static(name string) (string, error) {
	raw, err := embedded.ReadFile("files/" + name)
	return string(raw), err
}

// EgressRules renders the nftables baseline.
func EgressRules(o Options) (string, error) {
	if err := o.Validate(); err != nil {
		return "", err
	}
	return render("lr-egress.nft.tmpl", o)
}

// Files returns every guest file in write order, sidecar unit last.
func Files(o Options, sc Sidecar) ([]File, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	var out []File
	add := func(path, mode, tmpl string, isTemplate bool) error {
		var c string
		var err error
		if isTemplate {
			c, err = render(tmpl, o)
		} else {
			c, err = static(tmpl)
		}
		if err != nil {
			return err
		}
		out = append(out, File{Path: path, Mode: mode, Content: c})
		return nil
	}
	steps := []struct {
		path, mode, src string
		tmpl            bool
	}{
		{EgressRulesPath, "0644", "lr-egress.nft.tmpl", true},
		{"/etc/systemd/system/" + IsolationUnit, "0644", "lr-isolation.service", false},
		{dockerDropinPath, "0644", "docker-dropin.conf", false},
		{dockerDaemonPath, "0644", "daemon.json.tmpl", true},
		{CheckScriptPath, "0755", "lr-isolation-check.sh.tmpl", true},
		{"/etc/systemd/system/" + CheckUnit, "0644", "lr-isolation-check.service", false},
		{ClockDropinPath, "0644", "chrony-clock.conf", false},
	}
	for _, s := range steps {
		if err := add(s.path, s.mode, s.src, s.tmpl); err != nil {
			return nil, err
		}
	}
	out = append(out, relayFiles(o)...)
	out = append(out, recheckFiles(o)...)
	if sc.UnitContent != "" {
		out = append(out, File{Path: "/etc/systemd/system/" + sc.UnitName, Mode: "0644", Content: sc.UnitContent})
	}
	return out, nil
}

func relayName(port int) string { return fmt.Sprintf("lr-loopback6-%d", port) }

func relayFiles(o Options) []File {
	var out []File
	for _, p := range o.LoopbackRelayPorts {
		name := relayName(p)
		out = append(out,
			File{Path: unitDir + name + ".socket", Mode: "0644", Content: fmt.Sprintf("[Unit]\nDescription=Levelrail IPv6 loopback relay\n\n[Socket]\nListenStream=[::1]:%d\n\n[Install]\nWantedBy=sockets.target\n", p)},
			File{Path: unitDir + name + ".service", Mode: "0644", Content: fmt.Sprintf("[Unit]\nDescription=Levelrail IPv6 loopback relay\n\n[Service]\nExecStart=%s 127.0.0.1:%d\n", socketProxy, p)},
		)
	}
	return out
}

func recheckFiles(o Options) []File {
	if !o.DockerSocket {
		return nil
	}
	return []File{
		{Path: unitDir + recheckUnit, Mode: "0644", Content: "[Unit]\nDescription=Levelrail periodic isolation self-check\n\n[Service]\nType=oneshot\nExecStart=" + CheckScriptPath + "\n"},
		{Path: unitDir + RecheckTimer, Mode: "0644", Content: fmt.Sprintf("[Unit]\nDescription=Levelrail periodic isolation self-check\n\n[Timer]\nOnBootSec=%[1]ds\nOnUnitActiveSec=%[1]ds\nAccuracySec=5s\n\n[Install]\nWantedBy=timers.target\n", o.RecheckSec)},
	}
}

// socketAccess is the provision step for host Docker access. {{.User}} is filled in by Lima, which
// reads every provision script as a template. SocketUser needs no new login session, unlike a group.
func socketAccess(o Options) string {
	if o.DockerSocket {
		return "install -d -m 0755 " + path.Dir(socketDropinPath) + "\n" +
			"printf '[Socket]\\nSocketUser=%s\\n' '{{.User}}' > " + socketDropinPath + "\n" +
			"systemctl daemon-reload\nchown '{{.User}}' " + dockerSockPath + "\n" +
			"systemctl enable " + RecheckTimer + "\nsystemctl restart " + RecheckTimer + "\n"
	}
	return "if [ -e " + socketDropinPath + " ]; then rm -f " + socketDropinPath + "; systemctl daemon-reload; chown root " + dockerSockPath + "; fi\n" +
		"if [ -e " + unitDir + RecheckTimer + " ]; then systemctl disable --now " + RecheckTimer + "; rm -f " + unitDir + RecheckTimer + " " + unitDir + recheckUnit + "; systemctl daemon-reload; fi\n"
}

// CheckScript renders the self-check alone, so the host can run a fresh copy of it.
func CheckScript(o Options) (string, error) {
	if err := o.Validate(); err != nil {
		return "", err
	}
	return render("lr-isolation-check.sh.tmpl", o)
}

func ensureTrailingNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// installedCheck sets LR_READY when every package of the baseline is fully installed.
const installedCheck = `LR_READY=1
for p in nftables iproute2 docker.io; do
  [ "$(dpkg-query -W -f='${db:Status-Status}' "$p" 2>/dev/null)" = installed ] || LR_READY=0
done
`

const aptSources = "/etc/apt/sources.list.d/ubuntu.sources"

// The characters exclude quotes, spaces and the sed delimiter, so the value is inert in the script.
var packageMirrorRe = regexp.MustCompile(`^https://[A-Za-z0-9.\-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~\-/]*)?$`)

// CheckPackageMirror accepts a plain https address.
func CheckPackageMirror(v string) error {
	if !packageMirrorRe.MatchString(v) {
		return fmt.Errorf("the package mirror must be a plain https address without credentials or a query")
	}
	return nil
}

// packageSource points apt at the mirror, or puts the original source back when it is unset.
func packageSource(mirror string) string {
	orig := aptSources + ".lr-orig"
	if mirror == "" {
		return "if [ -e " + orig + " ]; then mv " + orig + " " + aptSources + "; fi\n"
	}
	// Stanzas for the security pocket keep their own source: a stale mirror must not withhold fixes.
	return "[ -e " + orig + " ] || cp " + aptSources + " " + orig + "\n" +
		"awk -v m='" + mirror + "' '" + mirrorAwk + "' " + orig + " > " + aptSources + "\n"
}

const mirrorAwk = `BEGIN{RS="";FS="\n";OFS="\n";ORS="\n\n"} {sec=0; for(i=1;i<=NF;i++) if($i ~ /^Suites:.*-security/) sec=1; if(!sec) for(i=1;i<=NF;i++) if($i ~ /^URIs:/) $i="URIs: " m; print}`

// autoUpgrades turns unattended security upgrades on whatever the image ships.
const autoUpgrades = `cat > /etc/apt/apt.conf.d/20auto-upgrades <<'LR_APT'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
LR_APT
`

// ProvisionScript returns one root shell script: files first, then the firewall,
// then Docker (so Docker can only start behind the baseline), then the sidecar.
func ProvisionScript(o Options, sc Sidecar) (string, error) {
	files, err := Files(o, sc)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#!/bin/bash\nset -eux -o pipefail\n")
	b.WriteString(stageHelpers)
	b.WriteString(markerScript(o))
	for i, f := range files {
		delim := fmt.Sprintf("LR_EOF_%d", i)
		if strings.Contains(f.Content, delim) {
			return "", fmt.Errorf("content of %s contains the heredoc delimiter", f.Path)
		}
		fmt.Fprintf(&b, "install -d -m 0755 \"$(dirname %s)\"\n", f.Path)
		fmt.Fprintf(&b, "cat > %s <<'%s'\n%s%s\n", f.Path, delim, ensureTrailingNewline(f.Content), delim)
		fmt.Fprintf(&b, "chmod %s %s\n", f.Mode, f.Path)
	}
	b.WriteString(networkScript(o))
	b.WriteString(loadAllowed(o, true))
	b.WriteString("export DEBIAN_FRONTEND=noninteractive\n")
	// A boot that was cut off mid install leaves dpkg half done, which blocks every later apt run.
	// The units are loaded first, so a package configured here still starts behind the baseline.
	b.WriteString("lr_stage repair\nsystemctl daemon-reload\ndpkg --configure -a || true\n")
	// A finished setup needs no package download, so it also starts without internet.
	b.WriteString(installedCheck)
	b.WriteString(packageSource(o.PackageMirror))
	b.WriteString(autoUpgrades)
	b.WriteString("if [ \"$LR_READY\" = 0 ]; then\n")
	b.WriteString("lr_stage index\napt-get update -y\n")
	b.WriteString("lr_stage repair\napt-get install -y -f --no-install-recommends\n")
	b.WriteString("lr_stage firewall\napt-get install -y --no-install-recommends nftables iproute2\n")
	b.WriteString("fi\n")
	// restart, not enable --now: an already active unit would keep stale rules.
	b.WriteString("systemctl daemon-reload\nsystemctl enable " + IsolationUnit + "\nsystemctl restart " + IsolationUnit + "\n")
	b.WriteString(loadAllowed(o, false))
	b.WriteString("systemctl try-restart " + ClockService + " || true\n")
	b.WriteString("lr_stage docker\nif [ \"$LR_READY\" = 0 ]; then apt-get install -y --no-install-recommends docker.io; fi\n")
	b.WriteString("systemctl enable --now docker.service\n")
	b.WriteString(restartForNetwork(sc))
	b.WriteString(socketAccess(o))
	if sc.UnitContent != "" {
		fmt.Fprintf(&b, "if [ -x %s ]; then systemctl enable --now %s; fi\n", sc.BinaryPath, sc.UnitName)
	}
	// Tolerated on failure: the host side verifies who holds [::1] before showing any link.
	for _, p := range o.LoopbackRelayPorts {
		fmt.Fprintf(&b, "systemctl enable %[1]s.socket\nsystemctl restart %[1]s.socket || true\n", relayName(p))
	}
	b.WriteString("lr_stage check\nsystemctl enable " + CheckUnit + "\nsystemctl restart " + CheckUnit + " || true\n")
	b.WriteString("lr_stage done\n")
	return b.String(), nil
}

type cloudConfig struct {
	Packages   []string    `yaml:"packages"`
	WriteFiles []cloudFile `yaml:"write_files"`
	RunCmd     [][]string  `yaml:"runcmd"`
}

type cloudFile struct {
	Path        string `yaml:"path"`
	Permissions string `yaml:"permissions"`
	Owner       string `yaml:"owner"`
	Content     string `yaml:"content"`
}

// UserData renders the same baseline as cloud-init user-data, for images that
// boot without Lima (marketplace images, the WSL slice).
func UserData(o Options, sc Sidecar) (string, error) {
	if o.DockerSocket {
		return "", fmt.Errorf("host Docker access is only supported under Lima")
	}
	if !o.Network.empty() {
		return "", fmt.Errorf("private hosts, a proxy and a company CA are only supported under Lima")
	}
	files, err := Files(o, sc)
	if err != nil {
		return "", err
	}
	cc := cloudConfig{Packages: []string{"nftables", "iproute2"}}
	for _, f := range files {
		cc.WriteFiles = append(cc.WriteFiles, cloudFile{Path: f.Path, Permissions: f.Mode, Owner: "root:root", Content: f.Content})
	}
	cc.RunCmd = [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "try-restart", ClockService},
		{"systemctl", "enable", IsolationUnit},
		{"systemctl", "restart", IsolationUnit},
		{"apt-get", "install", "-y", "--no-install-recommends", "docker.io"},
		{"systemctl", "enable", "--now", "docker.service"},
		{"systemctl", "enable", "--now", CheckUnit},
	}
	for _, p := range o.LoopbackRelayPorts {
		cc.RunCmd = append(cc.RunCmd, []string{"systemctl", "enable", "--now", relayName(p) + ".socket"})
	}
	if sc.UnitContent != "" {
		cc.RunCmd = append(cc.RunCmd, []string{"systemctl", "enable", "--now", sc.UnitName})
	}
	raw, err := yaml.Marshal(cc)
	if err != nil {
		return "", err
	}
	return "#cloud-config\n" + string(raw), nil
}

// Check is one line of the guest self-check result.
type Check struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail"`
}

// Status is the parsed self-check file.
type Status struct {
	Result    string  `json:"result"`
	BootID    string  `json:"boot_id"`
	CheckedAt string  `json:"checked_at"`
	Checks    []Check `json:"checks"`
}

// Passed is true only when every check passed.
func (s Status) Passed() bool {
	if s.Result != "pass" || len(s.Checks) == 0 {
		return false
	}
	for _, c := range s.Checks {
		if c.Result != "pass" {
			return false
		}
	}
	return true
}

// ParseStatus parses the file read from StatusPath and requires it to belong to
// the current boot (bootID is /proc/sys/kernel/random/boot_id read over limactl).
// It only catches stale files: root inside the guest can write any status.
func ParseStatus(raw []byte, bootID string) (Status, error) {
	var s Status
	if err := json.Unmarshal(raw, &s); err != nil {
		return Status{}, fmt.Errorf("isolation status: %w", err)
	}
	if s.Result != "pass" && s.Result != "fail" {
		return Status{}, fmt.Errorf("isolation status: unknown result %q", s.Result)
	}
	if s.CheckedAt == "" {
		return Status{}, fmt.Errorf("isolation status: missing checked_at")
	}
	if bootID == "" || s.BootID != strings.TrimSpace(bootID) {
		return Status{}, fmt.Errorf("isolation status: boot id %q does not match the running guest", s.BootID)
	}
	return s, nil
}
