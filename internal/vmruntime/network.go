package vmruntime

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

// Env names that seed the work network settings at init. The Mac's own HTTP_PROXY is never read.
const (
	EnvPrivateHosts    = "APP_VM_PRIVATE_HOSTS"
	EnvPrivateHostsMax = "APP_VM_PRIVATE_HOSTS_MAX"
	EnvProxy           = "APP_VM_PROXY"
	EnvNoProxy         = "APP_VM_NO_PROXY"
	EnvCAFile          = "APP_VM_CA_FILE"
)

const (
	// DefaultPrivateHostsMax seeds the limit.
	DefaultPrivateHostsMax = 16
	// PrivateHostsCeiling bounds any stored limit.
	PrivateHostsCeiling = 64
	// Bounds that keep one entry or file from growing the guest script without limit.
	pinsPerHostMax   = 16
	noProxyMax       = 64
	hostNameMax      = 253
	companyCAMaxSize = 256 << 10

	proxyFile     = "proxy-url"
	companyCAFile = "company-ca.pem"
	portMax       = 65535
	blockPrivate  = "PRIVATE KEY"
	blockCert     = "CERTIFICATE"
)

// PrivateHost is one named exception. Pins are the addresses the name had when the user added or
// refreshed it; a later DNS answer never opens anything by itself.
type PrivateHost struct {
	Host string       `json:"host"`
	Port uint16       `json:"port"`
	Pins []netip.Addr `json:"pins,omitempty"`
}

func (h PrivateHost) String() string { return net.JoinHostPort(h.Host, strconv.Itoa(int(h.Port))) }

// Pairs are the pinned addresses with the port.
func (h PrivateHost) Pairs() []netip.AddrPort {
	// ref: 2b278432d0fb
	var out []netip.AddrPort
	for _, a := range h.Pins {
		out = append(out, netip.AddrPortFrom(a, h.Port))
	}
	return out
}

// Proxy is the outbound proxy of the VM, without its credentials.
type Proxy struct {
	Scheme string `json:"scheme"`
	PrivateHost
	Authenticated bool `json:"authenticated,omitempty"`
	// Revision changes on every `vm set proxy`, so a changed password is seen as pending.
	Revision int64 `json:"revision"`
}

// Address is the proxy without credentials.
func (p Proxy) Address() string { return p.Scheme + "://" + p.String() }

// CompanyCA describes the stored bundle. The certificates are in their own file.
type CompanyCA struct {
	SHA256       string `json:"sha256"`
	Certificates int    `json:"certificates"`
}

// AppliedNetwork is what the running guest was last given.
type AppliedNetwork struct {
	Hosts      []netip.AddrPort `json:"hosts,omitempty"`
	ProxyPairs []netip.AddrPort `json:"proxy_pairs,omitempty"`
	Revoked    []netip.AddrPort `json:"revoked,omitempty"`
	// Unconfirmed means the last change of the running list failed, so Hosts holds all that may be open.
	Unconfirmed   bool     `json:"unconfirmed,omitempty"`
	ProxyRevision int64    `json:"proxy_revision,omitempty"`
	NoProxy       []string `json:"no_proxy,omitempty"`
	CASHA256      string   `json:"ca_sha256,omitempty"`
}

func sortedPairs(lists ...[]netip.AddrPort) []netip.AddrPort {
	out := slices.Concat(lists...)
	slices.SortFunc(out, netip.AddrPort.Compare)
	return slices.Compact(out)
}

// HostPairs are the pinned pairs of the named hosts.
func (s Settings) HostPairs() []netip.AddrPort {
	var out []netip.AddrPort
	for _, h := range s.PrivateHosts {
		out = append(out, h.Pairs()...)
	}
	return sortedPairs(out)
}

// ProxyPairs are the pinned pairs of a proxy on a private address.
func (s Settings) ProxyPairs() []netip.AddrPort {
	if s.Proxy == nil {
		return nil
	}
	return sortedPairs(s.Proxy.Pairs())
}

// AllowedPairs is every private address and port the VM may reach.
func (s Settings) AllowedPairs() []netip.AddrPort { return sortedPairs(s.HostPairs(), s.ProxyPairs()) }

// AppliedNow is the record a start with these settings leaves.
func (s Settings) AppliedNow() *AppliedNetwork {
	a := &AppliedNetwork{Hosts: s.HostPairs(), ProxyPairs: s.ProxyPairs(), NoProxy: s.NoProxy}
	if s.Proxy != nil {
		a.ProxyRevision = s.Proxy.Revision
	}
	if s.CompanyCA != nil {
		a.CASHA256 = s.CompanyCA.SHA256
	}
	return a
}

// Pairs is everything open in the running guest. A nil record means nothing is.
func (a *AppliedNetwork) Pairs() []netip.AddrPort {
	if a == nil {
		return nil
	}
	return sortedPairs(a.Hosts, a.ProxyPairs)
}

// Next is the record after a live change of the open pairs. Everything recorded or named in closed that
// is no longer open stays revoked until the next boot, or its open connections would go on.
func (a *AppliedNetwork) Next(hosts, proxy, closed []netip.AddrPort) *AppliedNetwork {
	n := AppliedNetwork{}
	if a != nil {
		n = *a
	}
	n.Hosts, n.ProxyPairs, n.Unconfirmed = hosts, proxy, false
	open := n.Pairs()
	n.Revoked = slices.DeleteFunc(sortedPairs(a.Pairs(), n.Revoked, closed), func(p netip.AddrPort) bool { return slices.Contains(open, p) })
	return &n
}

func (s Settings) pendingNetwork() []string {
	was, now := s.Applied.Network, s.AppliedNow()
	if was == nil {
		was = &AppliedNetwork{}
	}
	var out []string
	if was.Unconfirmed || !slices.Equal(was.Hosts, now.Hosts) {
		out = append(out, "private-hosts")
	}
	if was.ProxyRevision != now.ProxyRevision || !slices.Equal(was.ProxyPairs, now.ProxyPairs) {
		out = append(out, "proxy")
	}
	if !slices.Equal(was.NoProxy, now.NoProxy) {
		out = append(out, "no-proxy")
	}
	if was.CASHA256 != now.CASHA256 {
		out = append(out, "ca-file")
	}
	return out
}

// guestNoProxy sends opened private hosts direct: that is what naming them is for.
func (s Settings) guestNoProxy() []string {
	out := slices.Clone(s.NoProxy)
	for _, h := range s.PrivateHosts {
		if s.Proxy != nil && h.Host == s.Proxy.Host {
			continue
		}
		out = append(out, h.Host)
	}
	return out
}

var (
	labelRe = lazyre.New(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)
	// The C library reads a last part such as 1 or 0x7f as a number, so 0x7f.1 would be an address.
	numericRe = regexp.MustCompile(`^(0x[0-9a-f]*|[0-9]+)$`)
)

// Names that mean this computer or a metadata service whatever DNS says.
var refusedNames = []string{"localhost", "host.docker.internal", "gateway.docker.internal", "host.lima.internal", "metadata.google.internal"}

// cleanHost accepts one IPv4 address or one exact host name, in lower case.
func cleanHost(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if strings.ContainsAny(h, "*?") {
		return "", errors.New("wildcards are not allowed; name each host")
	}
	if strings.Contains(h, "/") {
		return "", errors.New("address ranges are not allowed; name each host")
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if !a.Is4() {
			return "", errors.New("only IPv4 addresses and host names are supported")
		}
		return a.String(), nil
	}
	h = strings.TrimSuffix(h, ".")
	labels := strings.Split(h, ".")
	if len(h) > hostNameMax || numericRe.MatchString(labels[len(labels)-1]) || slices.ContainsFunc(labels, func(l string) bool { return !labelRe.MatchString(l) }) {
		return "", errors.New("not a host name or a plain IPv4 address")
	}
	if slices.Contains(refusedNames, h) || strings.HasSuffix(h, ".localhost") {
		return "", errors.New("this name means the computer itself or a metadata service, which the VM never reaches")
	}
	return h, nil
}

// ParsePrivateHost reads host:port. The port is required, so one entry opens one service.
func ParsePrivateHost(raw string) (PrivateHost, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(raw))
	if err != nil {
		return PrivateHost{}, fmt.Errorf("private host %q must be host:port, such as git.corp.example:443", raw)
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return PrivateHost{}, fmt.Errorf("private host %q needs a port from 1 to %d", raw, portMax)
	}
	h, err := cleanHost(host)
	if err != nil {
		return PrivateHost{}, fmt.Errorf("private host %q: %w", raw, err)
	}
	return PrivateHost{Host: h, Port: uint16(n)}, nil
}

// Resolver looks a name up with this computer's resolver.
type Resolver func(ctx context.Context, host string) ([]netip.Addr, error)

// Pin resolves host to the exact private addresses to open. One forbidden answer refuses them all: a
// name that also points at loopback, metadata or this computer (own) is misused or being rebound.
func Pin(ctx context.Context, host string, resolve Resolver, own []netip.Addr) ([]netip.Addr, error) {
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else {
		if addrs, err = resolve(ctx, host); err != nil {
			return nil, fmt.Errorf("%s could not be resolved on this computer (is the VPN on?): %w", host, err)
		}
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%s has no address", host)
	}
	opts := guest.DefaultOptions()
	var pins []netip.Addr
	for _, a := range addrs {
		a = a.Unmap().WithZone("")
		if err := checkNotOwn(a, own); err != nil {
			return nil, fmt.Errorf("%s: %w", host, err)
		}
		err := opts.CheckPrivateAddr(a)
		switch {
		case err == nil:
			pins = append(pins, a)
		case errors.Is(err, guest.ErrPublicAddress):
		case !a.Is4() && a.IsPrivate():
			// Stays blocked. The IPv4 answers of the same name still count.
		default:
			return nil, fmt.Errorf("%s: %s %w", host, a, err)
		}
	}
	slices.SortFunc(pins, netip.Addr.Compare)
	pins = slices.Compact(pins)
	if len(pins) > pinsPerHostMax {
		return nil, fmt.Errorf("%s has %d private addresses, more than the limit of %d", host, len(pins), pinsPerHostMax)
	}
	return pins, nil
}

func checkNotOwn(a netip.Addr, own []netip.Addr) error {
	if slices.Contains(own, a) {
		return fmt.Errorf("%s is an address of this computer, which the VM never reaches", a)
	}
	return nil
}

// WithoutOwn splits off the pairs whose address belongs to this computer.
func WithoutOwn(pairs []netip.AddrPort, own []netip.Addr) (keep, mine []netip.AddrPort) {
	for _, p := range pairs {
		if checkNotOwn(p.Addr(), own) != nil {
			mine = append(mine, p)
			continue
		}
		keep = append(keep, p)
	}
	return keep, mine
}

// CheckPins refuses stored pins that have become an address of this computer.
func (s Settings) CheckPins(own []netip.Addr) error {
	for _, p := range s.AllowedPairs() {
		if err := checkNotOwn(p.Addr(), own); err != nil {
			return fmt.Errorf("private host pin %w; refresh or remove that host", err)
		}
	}
	return nil
}

func (s Settings) privateHostsLimit() int {
	if s.PrivateHostsMax <= 0 {
		return DefaultPrivateHostsMax
	}
	return min(s.PrivateHostsMax, PrivateHostsCeiling)
}

// validateNetwork covers a settings file edited by hand as well as command input. The pinned
// addresses themselves are checked again by the guest options on every render.
func (s Settings) validateNetwork() error {
	if n := len(s.PrivateHosts); n > s.privateHostsLimit() {
		return fmt.Errorf("%d private hosts exceed the limit of %d", n, s.privateHostsLimit())
	}
	seen := map[string]bool{}
	for _, h := range s.PrivateHosts {
		if err := h.validate(); err != nil {
			return err
		}
		if seen[h.String()] {
			return fmt.Errorf("private host %s is listed twice", h)
		}
		seen[h.String()] = true
	}
	if s.Proxy != nil {
		if err := s.Proxy.validate(); err != nil {
			return err
		}
		if s.Proxy.Scheme != "http" && s.Proxy.Scheme != "https" {
			return errors.New("proxy scheme must be http or https")
		}
	}
	_, err := ParseNoProxy(strings.Join(s.NoProxy, ","))
	return err
}

func (h PrivateHost) validate() error {
	p, err := ParsePrivateHost(h.String())
	if err != nil {
		return err
	}
	if p.Host != h.Host {
		return fmt.Errorf("private host %q is not in its normal form", h.Host)
	}
	if len(h.Pins) > pinsPerHostMax {
		return fmt.Errorf("private host %s has too many addresses", h)
	}
	// A literal address opens itself and nothing else.
	if a, err := netip.ParseAddr(h.Host); err == nil && slices.ContainsFunc(h.Pins, func(p netip.Addr) bool { return p != a }) {
		return fmt.Errorf("private host %s is pinned to another address", h)
	}
	return nil
}

// ParseNoProxy reads a comma separated list of hosts, .domains, addresses and ranges.
func ParseNoProxy(raw string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if _, err := netip.ParsePrefix(p); err != nil {
			if _, err := cleanHost(strings.TrimPrefix(p, ".")); err != nil {
				return nil, fmt.Errorf("no-proxy entry %q: %w", part, err)
			}
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > noProxyMax {
		return nil, fmt.Errorf("no-proxy has %d entries, more than the limit of %d", len(out), noProxyMax)
	}
	return out, nil
}

func (s *Settings) seedNetwork(env Lookup) error {
	raw, _ := env(EnvPrivateHosts)
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		h, err := ParsePrivateHost(part)
		if err != nil {
			return fmt.Errorf("%s: %w", EnvPrivateHosts, err)
		}
		s.PrivateHosts = append(s.PrivateHosts, h)
	}
	var err error
	if s.PrivateHostsMax, err = IntEnv(env, EnvPrivateHostsMax, DefaultPrivateHostsMax); err != nil {
		return err
	}
	if s.PrivateHostsMax < 1 || s.PrivateHostsMax > PrivateHostsCeiling {
		return fmt.Errorf("%s must be 1 to %d", EnvPrivateHostsMax, PrivateHostsCeiling)
	}
	raw, _ = env(EnvNoProxy)
	if s.NoProxy, err = ParseNoProxy(raw); err != nil {
		return fmt.Errorf("%s: %w", EnvNoProxy, err)
	}
	return nil
}

// errProxyURL never quotes the input, which may hold a password.
var errProxyURL = errors.New("the proxy must look like http://host:port or http://user:password@host:port, with nothing after the port")

// ParseProxy splits a proxy URL into its public part and the full URL. Errors never contain the input.
func ParseProxy(raw string) (Proxy, guest.Secret, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Proxy{}, guest.Secret{}, errProxyURL
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return Proxy{}, guest.Secret{}, errProxyURL
	}
	host, err := cleanHost(u.Hostname())
	if a, perr := netip.ParseAddr(u.Hostname()); perr == nil && a.IsLoopback() {
		err = errors.New("a proxy on this computer's loopback cannot be reached from the VM")
	}
	if err != nil {
		return Proxy{}, guest.Secret{}, fmt.Errorf("proxy host: %w", err)
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return Proxy{}, guest.Secret{}, errProxyURL
	}
	p := Proxy{Scheme: u.Scheme, PrivateHost: PrivateHost{Host: host, Port: uint16(port)}}
	auth := ""
	if u.User != nil {
		pw, _ := u.User.Password()
		if u.User.Username() == "" || strings.ContainsFunc(u.User.Username()+pw, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return Proxy{}, guest.Secret{}, errProxyURL
		}
		p.Authenticated = true
		auth = escapeUserinfo(u.User.Username()) + ":" + escapeUserinfo(pw) + "@"
	}
	return p, guest.NewSecret(p.Scheme + "://" + auth + p.String()), nil
}

// escapeUserinfo encodes everything but unreserved characters, so the URL is inert in the apt,
// systemd and shell files it is written to.
func escapeUserinfo(v string) string {
	var b strings.Builder
	for i := range len(v) {
		c := v[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// ParseCompanyCA returns one clean PEM block per certificate. Only certificate authorities are kept
// and a file with a private key is refused.
func ParseCompanyCA(raw []byte) ([]string, error) {
	var out []string
	for rest := raw; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if strings.HasSuffix(b.Type, blockPrivate) {
			return nil, errors.New("the file holds a private key; export only the CA certificate")
		}
		if b.Type != blockCert {
			return nil, errors.New("the file holds something other than certificates")
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, errors.New("the file holds a certificate that cannot be read")
		}
		if !c.BasicConstraintsValid || !c.IsCA {
			return nil, errors.New("the file holds a certificate that is not a certificate authority")
		}
		text := string(pem.EncodeToMemory(&pem.Block{Type: blockCert, Bytes: b.Bytes}))
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the file holds no PEM certificate")
	}
	return out, nil
}

// ProxyPath and CompanyCAPath are the 0600 host files beside the settings. `vm export` leaves them out.
func ProxyPath(dataDir string) string { return filepath.Join(dataDir, proxyFile) }

// CompanyCAPath is the stored copy, so a later change of the user's file applies nothing by itself.
func CompanyCAPath(dataDir string) string { return filepath.Join(dataDir, companyCAFile) }

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ReadCompanyCA validates the file a user named and returns what to store.
func ReadCompanyCA(path string) ([]byte, *CompanyCA, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("company CA file: %w", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > companyCAMaxSize {
		return nil, nil, fmt.Errorf("company CA file must be a regular file of at most %d KiB", companyCAMaxSize>>10)
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-chosen path
	if err != nil {
		return nil, nil, fmt.Errorf("company CA file: %w", err)
	}
	certs, err := ParseCompanyCA(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("company CA: %w", err)
	}
	body := []byte(strings.Join(certs, ""))
	return body, &CompanyCA{SHA256: sha256Hex(body), Certificates: len(certs)}, nil
}

// LoadNetworkSecrets adds the proxy URL and CA to the guest network settings. It fails when a file is
// missing or no longer matches the settings, so a credential never goes to another proxy.
func (s Settings) LoadNetworkSecrets(dataDir string, n *guest.Network) error {
	if s.Proxy != nil {
		raw, err := os.ReadFile(ProxyPath(dataDir))
		if err != nil {
			return fmt.Errorf("the stored proxy cannot be read; set it again: %w", err)
		}
		p, secret, err := ParseProxy(string(raw))
		if err != nil || p.Address() != s.Proxy.Address() || p.Authenticated != s.Proxy.Authenticated {
			return errors.New("the stored proxy does not match the settings; set it again")
		}
		n.ProxyURL = secret
	}
	if s.CompanyCA != nil {
		raw, err := os.ReadFile(CompanyCAPath(dataDir))
		if err != nil {
			return fmt.Errorf("the stored company CA cannot be read; set it again: %w", err)
		}
		if sha256Hex(raw) != s.CompanyCA.SHA256 {
			return errors.New("the stored company CA was changed outside the CLI; set it again")
		}
		if n.CACerts, err = ParseCompanyCA(raw); err != nil {
			return fmt.Errorf("company CA: %w", err)
		}
	}
	return nil
}
