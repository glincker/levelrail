package guest

import (
	"bytes"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// Guest files that carry the work network settings.
const (
	ProxyEnvPath = "/etc/levelrail/proxy.env"
	aptProxyPath = "/etc/apt/apt.conf.d/90levelrail-proxy"
	caDir        = "/usr/local/share/ca-certificates/"
	caPrefix     = "levelrail-company-"
	// SystemCABundle holds the system roots and the company CA after update-ca-certificates.
	SystemCABundle   = "/etc/ssl/certs/ca-certificates.crt"
	networkDirtyPath = "/etc/levelrail/.network-changed"
	isolationTable   = "inet lr_isolation"
	allowedSet       = "allowed_hosts"
	revokedSet       = "revoked_hosts"
	checkLockPath    = "/run/lr-isolation-check.lock"
	gatewayPrefixLen = 24
	pemCertificate   = "CERTIFICATE"
)

// Redacted replaces a Secret wherever it is printed or serialized.
const Redacted = "[redacted]"

// Secret is a value that must not reach logs or JSON. Reveal is the only way to read it.
type Secret struct{ v string }

// NewSecret wraps v.
func NewSecret(v string) Secret { return Secret{v: v} }

// Reveal returns the wrapped value.
func (s Secret) Reveal() string { return s.v }

// Format redacts every fmt verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(Redacted)) }

// MarshalText redacts JSON, YAML and text encoders.
func (s Secret) MarshalText() ([]byte, error) { return []byte(Redacted), nil }

// Network is the opt-in work network setup. The zero value changes nothing in the guest.
type Network struct {
	// Allowed are the exact private addresses and TCP ports the VM may reach.
	Allowed []netip.AddrPort
	// ProxyURL may hold credentials.
	ProxyURL Secret
	NoProxy  []string
	// CACerts are extra trusted roots, one PEM certificate each.
	CACerts []string
}

func (n Network) empty() bool {
	// ref: 7b898133aabd
	return len(n.Allowed) == 0 && n.ProxyURL.Reveal() == "" && len(n.CACerts) == 0
}

var (
	proxyURLRe = regexp.MustCompile(`^https?://([A-Za-z0-9._~%-]+(:[A-Za-z0-9._~%-]*)?@)?[A-Za-z0-9._-]+:[0-9]{1,5}$`)
	noProxyRe  = regexp.MustCompile(`^[A-Za-z0-9._:/-]+$`)
)

// Ranges an exception may be made in. Everything else is public or never allowed.
var openablePrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("100.64.0.0/10"),
}

// Addresses inside the openable ranges that are a metadata service or the Mac itself on some
// networks, plus the ranges the isolation check builds its probes in.
var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	netip.MustParsePrefix("100.100.100.100/32"), // Tailscale's service on the local machine
	netip.MustParsePrefix("10.99.98.0/23"),
}

// ErrPublicAddress marks an address the baseline already lets through.
var ErrPublicAddress = errors.New("is a public address, which the VM can already reach")

// CheckPrivateAddr reports whether a may be opened to the VM.
func (o Options) CheckPrivateAddr(a netip.Addr) error {
	a = a.Unmap()
	switch {
	case !a.IsValid():
		return errors.New("is not an address")
	case a.IsLoopback(), a.IsUnspecified():
		return errors.New("is a loopback address; the VM never reaches this computer")
	case a.IsLinkLocalUnicast(), a.IsMulticast():
		return errors.New("is link local or multicast, which includes cloud metadata services")
	case !a.Is4() && a.IsPrivate():
		return errors.New("is a private IPv6 address; only IPv4 can be allowed")
	case !a.Is4():
		return ErrPublicAddress
	}
	gw, err := netip.ParseAddr(o.HostGateway)
	if err != nil {
		return fmt.Errorf("host gateway: %w", err)
	}
	vmNet, err := gw.Prefix(gatewayPrefixLen)
	if err != nil {
		return err
	}
	if vmNet.Contains(a) {
		return errors.New("is on the VM's own network, which leads to this computer")
	}
	pool, err := netip.ParsePrefix(o.DockerPool)
	if err != nil {
		return fmt.Errorf("docker pool: %w", err)
	}
	if pool.Contains(a) {
		return fmt.Errorf("is inside %s, which the VM uses for its own containers", pool)
	}
	if slices.ContainsFunc(reservedPrefixes, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return errors.New("is reserved and can never be opened")
	}
	if !slices.ContainsFunc(openablePrefixes, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return ErrPublicAddress
	}
	return nil
}

func (o Options) checkPairs(pairs []netip.AddrPort) error {
	for _, p := range pairs {
		if p.Port() == 0 || !p.Addr().Is4() {
			return fmt.Errorf("private host %q must be an IPv4 address and port", p)
		}
		if err := o.CheckPrivateAddr(p.Addr()); err != nil {
			return fmt.Errorf("private host %s %w", p, err)
		}
	}
	return nil
}

func (o Options) validateNetwork() error {
	if err := o.checkPairs(o.Network.Allowed); err != nil {
		return err
	}
	if u := o.Network.ProxyURL.Reveal(); u != "" && !proxyURLRe.MatchString(u) {
		return errors.New("proxy URL has characters or parts that are not allowed")
	}
	for _, n := range o.Network.NoProxy {
		if !noProxyRe.MatchString(n) {
			return fmt.Errorf("no-proxy entry %q is not a host, domain or address range", n)
		}
	}
	for _, c := range o.Network.CACerts {
		b, rest := pem.Decode([]byte(c))
		// Compared to a fresh encoding, so nothing beside the certificate reaches the script.
		if b == nil || b.Type != pemCertificate || len(b.Headers) > 0 || len(bytes.TrimSpace(rest)) > 0 || string(pem.EncodeToMemory(b)) != c {
			return errors.New("company CA entry is not a single plain PEM certificate")
		}
	}
	return nil
}

// AllowedList is the expected content of the allow set, as the self-check compares it.
func (o Options) AllowedList() string {
	var out []string
	for _, p := range o.Network.Allowed {
		out = append(out, p.String())
	}
	return strings.Join(out, " ")
}

func elements(set string, pairs []netip.AddrPort) string {
	if len(pairs) == 0 {
		return ""
	}
	var e []string
	for _, p := range pairs {
		e = append(e, fmt.Sprintf("%s . %d", p.Addr(), p.Port()))
	}
	return fmt.Sprintf("add element %s %s { %s }\n", isolationTable, set, strings.Join(e, ", "))
}

// allowRules replaces both sets. nft applies a file as one transaction, so there is no open moment.
func allowRules(allowed, revoked []netip.AddrPort) string {
	return fmt.Sprintf("flush set %[1]s %[2]s\nflush set %[1]s %[3]s\n", isolationTable, allowedSet, revokedSet) +
		elements(allowedSet, allowed) + elements(revokedSet, revoked)
}

// ApplyAllowedScript changes the exceptions of a running guest. Revoked pairs also lose their open
// connections. The check script is replaced under its own lock, so no check sees a mismatch.
func ApplyAllowedScript(o Options, revoked []netip.AddrPort) (string, error) {
	check, err := CheckScript(o)
	if err != nil {
		return "", err
	}
	for _, r := range revoked {
		if slices.Contains(o.Network.Allowed, r) {
			return "", fmt.Errorf("private host %s is both allowed and revoked", r)
		}
	}
	const delim = "LR_EOF_CHECK"
	if strings.Contains(check, delim) {
		return "", errors.New("check script contains the heredoc delimiter")
	}
	next := CheckScriptPath + ".new"
	return "#!/bin/bash\nset -eu\nexec 9>" + checkLockPath + "\nflock 9\n" +
		"cat > " + next + " <<'" + delim + "'\n" + ensureTrailingNewline(check) + delim + "\n" +
		"chmod 0755 " + next + "\n" +
		"nft -f - <<'LR_EOF_NFT'\n" + allowRules(o.Network.Allowed, revoked) + "LR_EOF_NFT\n" +
		"mv " + next + " " + CheckScriptPath + "\n", nil
}

// noProxyList keeps guest, container and explicitly opened private traffic off the proxy.
func (o Options) noProxyList() string {
	// Link local is listed so metadata requests meet the firewall instead of the proxy.
	list := []string{"localhost", "127.0.0.1", "::1", ".localhost", "169.254.0.0/16", o.HostGateway, o.DockerPool}
	for _, n := range o.Network.NoProxy {
		if !slices.Contains(list, n) {
			list = append(list, n)
		}
	}
	return strings.Join(list, ",")
}

func heredoc(path, mode, delim, content string) string {
	// Written under a tight umask, so a credential is never briefly readable.
	return fmt.Sprintf("install -d -m 0755 \"$(dirname %[2]s)\"\nrm -f %[2]s\n(umask 077; cat > %[2]s) <<'%[3]s'\n%[4]s%[3]s\nchmod %[1]s %[2]s\n", mode, path, delim, ensureTrailingNewline(content))
}

// networkScript writes the proxy and company CA before the first package download, and removes
// them when they are no longer set. Tracing is off, so the boot log holds none of it.
func networkScript(o Options) string {
	n := o.Network
	var b strings.Builder
	b.WriteString("{ set +x; } 2>/dev/null\n")
	b.WriteString("lr_net_sum() { { cat " + ProxyEnvPath + " " + aptProxyPath + " " + caDir + caPrefix + "*.crt 2>/dev/null || true; } | sha256sum; }\n")
	b.WriteString("LR_NET_BEFORE=$(lr_net_sum)\n")
	if n.ProxyURL.Reveal() == "" {
		b.WriteString("rm -f " + ProxyEnvPath + " " + aptProxyPath + "\n")
	} else {
		u, np := n.ProxyURL.Reveal(), o.noProxyList()
		var env strings.Builder
		for _, kv := range [][2]string{{"HTTP_PROXY", u}, {"HTTPS_PROXY", u}, {"NO_PROXY", np}} {
			fmt.Fprintf(&env, "%s=%s\n%s=%s\n", kv[0], kv[1], strings.ToLower(kv[0]), kv[1])
		}
		b.WriteString(heredoc(ProxyEnvPath, "0600", "LR_EOF_PROXY", env.String()))
		b.WriteString(heredoc(aptProxyPath, "0600", "LR_EOF_APT", fmt.Sprintf("Acquire::http::Proxy \"%[1]s/\";\nAcquire::https::Proxy \"%[1]s/\";\n", u)))
	}
	b.WriteString("rm -f " + caDir + caPrefix + "*.crt\n")
	for i, c := range n.CACerts {
		b.WriteString(heredoc(fmt.Sprintf("%s%s%02d.crt", caDir, caPrefix, i), "0644", "LR_EOF_CA", c))
	}
	// The marker outlives an interrupted boot, so the next one still finishes the change.
	b.WriteString("if [ \"$LR_NET_BEFORE\" != \"$(lr_net_sum)\" ]; then touch " + networkDirtyPath + "; fi\nunset LR_NET_BEFORE\nset -x\n")
	b.WriteString("if [ -e " + networkDirtyPath + " ]; then update-ca-certificates --fresh; fi\n")
	return b.String()
}

// loadAllowed opens the exceptions. Before the first package install there may be no firewall yet.
func loadAllowed(o Options, early bool) string {
	if len(o.Network.Allowed) == 0 {
		return ""
	}
	load := "nft -f - <<'LR_EOF_ALLOW'\n" + allowRules(o.Network.Allowed, nil) + "LR_EOF_ALLOW\n"
	if early {
		return "if command -v nft >/dev/null; then\nnft -f " + EgressRulesPath + "\n" + load + "fi\n"
	}
	return load
}

// restartForNetwork makes services that started before this script pick up a changed proxy or CA.
func restartForNetwork(sc Sidecar) string {
	units := "docker.service"
	if sc.UnitContent != "" {
		units += " " + sc.UnitName
	}
	return "if [ -e " + networkDirtyPath + " ]; then systemctl try-restart " + units + "; rm -f " + networkDirtyPath + "; fi\n"
}
