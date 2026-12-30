package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

const (
	vmSettingOff      = "off"
	vmFromStdin       = "-"
	vmProxyInputBytes = 4 << 10
	vmResolveTimeout  = 5 * time.Second
	vmPushTimeout     = time.Minute
	egressOpen        = "open"
	egressPending     = "pending"
	egressUnresolved  = "unresolved"
	egressBlocked     = "blocked"
	egressClosing     = "closing"
	egressUnknown     = "unknown"
)

// networkKeys are the `vm set` keys that take text.
var networkKeys = []string{"proxy", "no-proxy", "ca-file"}

type vmEgressEntry struct {
	Host      string       `json:"host"`
	Port      uint16       `json:"port"`
	Addresses []netip.Addr `json:"addresses"`
	State     string       `json:"state"`  // open, pending, blocked, closing, unknown or unresolved
	Source    string       `json:"source"` // named, proxy or removed
}

type vmEgressList struct {
	Hosts []vmEgressEntry `json:"private_hosts"`
	Max   int             `json:"max"`
	// Unknown means the last start left no record, so the VM may reach more than is listed.
	Unknown bool `json:"unknown,omitempty"`
}

// vmNetworkStatus never carries proxy credentials or certificate content.
type vmNetworkStatus struct {
	PrivateHosts       []vmEgressEntry `json:"private_hosts"`
	Unknown            bool            `json:"unknown,omitempty"`
	Proxy              string          `json:"proxy,omitempty"`
	ProxyAuthenticated bool            `json:"proxy_authenticated,omitempty"`
	NoProxy            []string        `json:"no_proxy,omitempty"`
	CompanyCACerts     int             `json:"company_ca_certificates,omitempty"`
}

func hostOwnAddrs() ([]netip.Addr, error) {
	// ref: ba9539369141
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("list this computer's addresses: %w", err)
	}
	var out []netip.Addr
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out, nil
}

func hostResolve(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func readHiddenLine(stdout io.Writer) (string, error) {
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		_, _ = fmt.Fprint(stdout, "Proxy URL (input is hidden): ")
		b, err := readHidden(fd)
		_, _ = fmt.Fprintln(stdout)
		return string(b), err
	}
	b, err := io.ReadAll(io.LimitReader(os.Stdin, vmProxyInputBytes))
	return string(b), err
}

func (e *vmEnv) pin(ctx context.Context, host string) ([]netip.Addr, error) {
	own, err := e.ownAddrs()
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, vmResolveTimeout)
	defer cancel()
	return vmruntime.Pin(rctx, host, e.resolve, own)
}

func (e *vmEnv) pinNamed(ctx context.Context, h vmruntime.PrivateHost) (vmruntime.PrivateHost, error) {
	pins, err := e.pin(ctx, h.Host)
	if err != nil {
		return h, err
	}
	if len(pins) == 0 {
		return h, fmt.Errorf("%s has no private IPv4 address, so there is nothing to open: public addresses already work and private IPv6 stays blocked", h.Host)
	}
	h.Pins = pins
	return h, nil
}

func writeNetworkFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// CreateTemp makes the file 0600.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".network-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(body)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (e *vmEnv) preparedProxy(ctx context.Context, raw string) (*vmruntime.Proxy, guest.Secret, error) {
	p, secret, err := vmruntime.ParseProxy(raw)
	if err != nil {
		return nil, secret, err
	}
	// A proxy on a public address needs no exception, so no pins is fine here.
	if p.Pins, err = e.pin(ctx, p.Host); err != nil {
		return nil, secret, fmt.Errorf("proxy: %w", err)
	}
	p.Revision = time.Now().UnixNano()
	return &p, secret, nil
}

// seedNetwork finishes what the env seeds started at a first init: names are pinned and the proxy
// and CA are stored. The Mac's own proxy variables are not looked at.
func (e *vmEnv) seedNetwork(ctx context.Context, s *vmruntime.Settings, lookupEnv vmruntime.Lookup) error {
	for i, h := range s.PrivateHosts {
		pinned, err := e.pinNamed(ctx, h)
		if err != nil {
			return fmt.Errorf("%s: %w", vmruntime.EnvPrivateHosts, err)
		}
		s.PrivateHosts[i] = pinned
	}
	if raw, _ := lookupEnv(vmruntime.EnvProxy); strings.TrimSpace(raw) != "" {
		p, secret, err := e.preparedProxy(ctx, raw)
		if err != nil {
			return fmt.Errorf("%s: %w", vmruntime.EnvProxy, err)
		}
		if err := writeNetworkFile(vmruntime.ProxyPath(e.dataDir), []byte(secret.Reveal())); err != nil {
			return err
		}
		s.Proxy = p
	}
	if path, _ := lookupEnv(vmruntime.EnvCAFile); strings.TrimSpace(path) != "" {
		body, ca, err := vmruntime.ReadCompanyCA(strings.TrimSpace(path))
		if err != nil {
			return fmt.Errorf("%s: %w", vmruntime.EnvCAFile, err)
		}
		if err := writeNetworkFile(vmruntime.CompanyCAPath(e.dataDir), body); err != nil {
			return err
		}
		s.CompanyCA = ca
	}
	return nil
}

func (e *vmEnv) setNetwork(ctx context.Context, key, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	switch key {
	case "proxy":
		return e.setProxy(ctx, value, stdout, lookupEnv)
	case "ca-file":
		return e.setCAFile(ctx, value, stdout, lookupEnv)
	}
	var list []string
	if value != vmSettingOff {
		var err error
		if list, err = vmruntime.ParseNoProxy(value); err != nil {
			return err
		}
	}
	if err := e.storeNetwork(lookupEnv, func(s *vmruntime.Settings) error { s.NoProxy = list; return nil }, nil); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "no-proxy has %d entries.\n", len(list))
	e.printRestartHint(ctx, stdout)
	return nil
}

// storeNetwork saves a change once the result validates. files runs last before the save.
func (e *vmEnv) storeNetwork(lookupEnv vmruntime.Lookup, change func(*vmruntime.Settings) error, files func() error) error {
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	return e.mutate(func(s *vmruntime.Settings) error {
		if err := change(s); err != nil {
			return err
		}
		if err := s.Validate(l); err != nil {
			return err
		}
		if files == nil {
			return nil
		}
		return files()
	})
}

func (e *vmEnv) setProxy(ctx context.Context, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	// The template from init is only read at create and may hold the previous credentials.
	if err := os.Remove(filepath.Join(e.dataDir, "levelrail.yaml")); err != nil && !os.IsNotExist(err) {
		return err
	}
	if value == vmSettingOff {
		if err := e.mutate(func(s *vmruntime.Settings) error { s.Proxy = nil; return nil }); err != nil {
			return err
		}
		if err := os.Remove(vmruntime.ProxyPath(e.dataDir)); err != nil && !os.IsNotExist(err) {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "proxy off. The VM and its private files on this computer keep the old value until the next start.")
		e.printRestartHint(ctx, stdout)
		return nil
	}
	if value == vmFromStdin {
		var err error
		if value, err = e.secretInput(stdout); err != nil {
			return errors.New("the proxy URL could not be read from standard input")
		}
	} else if strings.Contains(value, "@") {
		return errors.New("a proxy URL with a password would stay in your shell history; run `" + cliProg + " vm set proxy -` and enter it there")
	}
	p, secret, err := e.preparedProxy(ctx, value)
	if err != nil {
		return err
	}
	if err := e.storeNetwork(lookupEnv, func(s *vmruntime.Settings) error { s.Proxy = p; return nil },
		func() error {
			return writeNetworkFile(vmruntime.ProxyPath(e.dataDir), []byte(secret.Reveal()))
		}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "proxy set to %s%s.\nEvery app in the VM can connect to that address, and through it reach whatever the proxy itself allows. Credentials are given to the VM's system services only, not to apps.\n", p.Address(), authNote(p.Authenticated))
	e.printRestartHint(ctx, stdout)
	return nil
}

func authNote(on bool) string {
	if on {
		return " (with credentials)"
	}
	return ""
}

func (e *vmEnv) setCAFile(ctx context.Context, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if value == vmSettingOff {
		if err := e.mutate(func(s *vmruntime.Settings) error { s.CompanyCA = nil; return nil }); err != nil {
			return err
		}
		if err := os.Remove(vmruntime.CompanyCAPath(e.dataDir)); err != nil && !os.IsNotExist(err) {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "Company CA removed.")
		e.printRestartHint(ctx, stdout)
		return nil
	}
	body, ca, err := vmruntime.ReadCompanyCA(value)
	if err != nil {
		return err
	}
	if err := e.storeNetwork(lookupEnv, func(s *vmruntime.Settings) error { s.CompanyCA = ca; return nil },
		func() error { return writeNetworkFile(vmruntime.CompanyCAPath(e.dataDir), body) }); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Company CA stored (%d certificates). The VM and its Docker engine will trust it for every connection. Later changes to your file are not picked up; set it again.\n", ca.Certificates)
	e.printRestartHint(ctx, stdout)
	return nil
}

// openStateUnknown is true when what the VM allows right now cannot be told from the record.
func openStateUnknown(s vmruntime.Settings, running bool, lookupErr error) bool {
	if lookupErr != nil {
		return true
	}
	return running && (s.Applied == nil || (s.Applied.Network != nil && s.Applied.Network.Unconfirmed))
}

func egressEntries(s vmruntime.Settings, running bool, lookupErr error) []vmEgressEntry {
	unknown := openStateUnknown(s, running, lookupErr)
	var live, blocked []netip.AddrPort
	if running && !unknown && s.Applied.Network != nil {
		live, blocked = s.Applied.Network.Pairs(), s.Applied.Network.Revoked
	}
	entry := func(h vmruntime.PrivateHost, source string) vmEgressEntry {
		x := vmEgressEntry{Host: h.Host, Port: h.Port, Addresses: slices.Clone(h.Pins), State: egressOpen, Source: source}
		if len(h.Pins) == 0 {
			x.Addresses, x.State = []netip.Addr{}, egressUnresolved
		}
		for _, a := range h.Pins {
			switch p := netip.AddrPortFrom(a, h.Port); {
			case slices.Contains(blocked, p):
				x.State = egressBlocked
			case !slices.Contains(live, p) && x.State != egressBlocked:
				x.State = egressPending
			}
		}
		if unknown {
			x.State = egressUnknown
		}
		return x
	}
	out := []vmEgressEntry{}
	for _, h := range s.PrivateHosts {
		out = append(out, entry(h, "named"))
	}
	if s.Proxy != nil && len(s.Proxy.Pins) > 0 {
		out = append(out, entry(s.Proxy.PrivateHost, "proxy"))
	}
	if !running || s.Applied == nil {
		return out
	}
	// Still open in the VM although nothing stored asks for it any more.
	stored := s.AllowedPairs()
	for _, p := range s.Applied.Network.Pairs() {
		if !slices.Contains(stored, p) {
			out = append(out, vmEgressEntry{Host: p.Addr().String(), Port: p.Port(), Addresses: []netip.Addr{p.Addr()}, State: egressClosing, Source: "removed"})
		}
	}
	return out
}

func (x vmEgressEntry) line() string {
	addrs := make([]string, 0, len(x.Addresses))
	for _, a := range x.Addresses {
		addrs = append(addrs, a.String())
	}
	return fmt.Sprintf("%s -> %s (%s, %s)", net.JoinHostPort(x.Host, strconv.Itoa(int(x.Port))), strings.Join(addrs, ", "), x.State, x.Source)
}

func networkStatus(s vmruntime.Settings, running bool, lookupErr error) vmNetworkStatus {
	n := vmNetworkStatus{PrivateHosts: egressEntries(s, running, lookupErr), NoProxy: s.NoProxy, Unknown: openStateUnknown(s, running, lookupErr)}
	if s.Proxy != nil {
		n.Proxy, n.ProxyAuthenticated = s.Proxy.Address(), s.Proxy.Authenticated
	}
	if s.CompanyCA != nil {
		n.CompanyCACerts = s.CompanyCA.Certificates
	}
	return n
}

func (n vmNetworkStatus) lines() []string {
	var out []string
	switch {
	case n.Unknown:
		out = append(out, "Private:    unknown, what the VM allows right now cannot be confirmed; restart it (`"+cliProg+" vm restart`)")
	case len(n.PrivateHosts) == 0:
		out = append(out, "Private:    none (all private addresses are blocked)")
	}
	for _, x := range n.PrivateHosts {
		out = append(out, "Private:    "+x.line())
	}
	if n.Proxy != "" {
		out = append(out, "Proxy:      "+n.Proxy+authNote(n.ProxyAuthenticated))
	}
	if n.CompanyCACerts > 0 {
		out = append(out, fmt.Sprintf("Company CA: %d certificates", n.CompanyCACerts))
	}
	return out
}

func (e *vmEnv) egress(ctx context.Context, prog string, args []string, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) int {
	usage := func(msg string) int {
		_, _ = fmt.Fprintf(stderr, "%s vm egress: %s\n", prog, msg)
		return exitUsage
	}
	if len(args) == 0 {
		return usage("want add, rm, refresh, list or test")
	}
	action := args[0]
	fs := flag.NewFlagSet(prog+" vm egress "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOut bool
	want := 1
	switch action {
	case "add", "rm":
	case "test":
		fs.BoolVar(&jsonOut, "json", false, "print the result as JSON")
	case "refresh":
		want = 0
	case "list":
		want = 0
		fs.BoolVar(&jsonOut, "json", false, "print the result as JSON")
	default:
		return usage(fmt.Sprintf("unknown command %q (add, rm, refresh, list, test)", action))
	}
	rest, err := parseShareArgs(fs, args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if len(rest) != want {
		return usage(fmt.Sprintf("%s takes %d argument(s)", action, want))
	}
	switch action {
	case "add":
		err = e.exclusive("egress", func() error { return e.egressAdd(ctx, rest[0], stdout, lookupEnv) })
	case "rm":
		err = e.exclusive("egress", func() error { return e.egressRemove(ctx, rest[0], stdout) })
	case "refresh":
		err = e.exclusive("egress", func() error { return e.egressRefresh(ctx, stdout, lookupEnv) })
	case "test":
		err = e.egressTest(ctx, rest[0], jsonOut, stdout, lookupEnv)
	default:
		err = e.egressShow(ctx, jsonOut, stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm egress %s: %v\n", prog, action, err)
		return vmExitFail
	}
	return exitOK
}

func (e *vmEnv) egressAdd(ctx context.Context, raw string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	h, err := vmruntime.ParsePrivateHost(raw)
	if err != nil {
		return err
	}
	if h, err = e.pinNamed(ctx, h); err != nil {
		return err
	}
	if err := e.storeNetwork(lookupEnv, func(s *vmruntime.Settings) error {
		s.PrivateHosts = append(slices.Clone(s.PrivateHosts), h)
		return nil
	}, nil); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Allowed %s at %v. Every app in the VM can connect to it once it is applied. All other private addresses stay blocked.\n", h, h.Pins)
	return e.applyHosts(ctx, stdout, false, nil)
}

// egressRemove never validates: closing access must work whatever else is wrong.
func (e *vmEnv) egressRemove(ctx context.Context, raw string, stdout io.Writer) error {
	target := strings.ToLower(strings.TrimSpace(raw))
	var closed []netip.AddrPort
	if err := e.mutate(func(s *vmruntime.Settings) error {
		i := slices.IndexFunc(s.PrivateHosts, func(h vmruntime.PrivateHost) bool { return h.String() == target })
		if i < 0 {
			return fmt.Errorf("no private host matches %q; see `"+cliProg+" vm egress list`", raw)
		}
		closed = s.PrivateHosts[i].Pairs()
		s.PrivateHosts = slices.Delete(slices.Clone(s.PrivateHosts), i, i+1)
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Removed %s from the list.\n", target)
	return e.applyHosts(ctx, stdout, false, closed)
}

// egressRefresh is the only way a changed DNS answer is taken over, and it shows every change.
func (e *vmEnv) egressRefresh(ctx context.Context, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	pins := map[string][]netip.Addr{}
	for _, h := range s.PrivateHosts {
		next, err := e.pinNamed(ctx, h)
		if err != nil {
			return fmt.Errorf("%w; nothing was changed", err)
		}
		pins[h.Host] = next.Pins
	}
	if s.Proxy != nil {
		next, err := e.pin(ctx, s.Proxy.Host)
		if err != nil {
			return fmt.Errorf("proxy: %w; nothing was changed", err)
		}
		pins[s.Proxy.Host] = next
	}
	var closed []netip.AddrPort
	changed := false
	if err := e.storeNetwork(lookupEnv, func(cur *vmruntime.Settings) error {
		renew := func(h *vmruntime.PrivateHost) {
			next, ok := pins[h.Host]
			if !ok || slices.Equal(next, h.Pins) {
				return
			}
			changed = true
			_, _ = fmt.Fprintf(stdout, "%s: %v -> %v\n", h, h.Pins, next)
			closed = append(closed, h.Pairs()...)
			h.Pins = next
		}
		for i := range cur.PrivateHosts {
			renew(&cur.PrivateHosts[i])
		}
		if cur.Proxy != nil {
			renew(&cur.Proxy.PrivateHost)
		}
		return nil
	}, nil); err != nil {
		return err
	}
	if !changed {
		_, _ = fmt.Fprintln(stdout, "No address changed.")
	}
	return e.applyHosts(ctx, stdout, true, closed)
}

func (e *vmEnv) egressShow(ctx context.Context, jsonOut bool, stdout io.Writer) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	limit := s.PrivateHostsMax
	if limit == 0 {
		limit = vmruntime.DefaultPrivateHostsMax
	}
	running, lookupErr := e.running(ctx)
	n := networkStatus(s, running, lookupErr)
	if jsonOut {
		return writeJSONValue(stdout, vmEgressList{Hosts: n.PrivateHosts, Max: limit, Unknown: n.Unknown})
	}
	for _, l := range (vmNetworkStatus{PrivateHosts: n.PrivateHosts, Unknown: n.Unknown}).lines() {
		_, _ = fmt.Fprintln(stdout, l)
	}
	return nil
}

// applyHosts brings a running VM in line with the named hosts. A changed proxy waits for the restart
// that hands it to the services, except when only its address was refreshed. closed are pairs to cut
// off even if nothing recorded them as open.
func (e *vmEnv) applyHosts(ctx context.Context, stdout io.Writer, refresh bool, closed []netip.AddrPort) error {
	inst, err := e.instance(ctx)
	if err != nil {
		return fmt.Errorf("saved, but the VM could not be checked: %w", err)
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	switch {
	case inst == nil || inst.Status == "Stopped" || inst.Status == "Uninitialized":
		_, _ = fmt.Fprintln(stdout, "Applies on the next `"+cliProg+" vm start`.")
		return nil
	case inst.Status != "Running" || s.Applied == nil:
		return fmt.Errorf("saved, but NOT applied: the VM is up without a finished start, so what it can reach now is unknown. Run `%[1]s vm restart`", cliProg)
	}
	var proxy []netip.AddrPort
	if a := s.Applied.Network; a != nil {
		proxy = a.ProxyPairs
		if refresh && s.Proxy != nil && a.ProxyRevision == s.Proxy.Revision {
			proxy = s.ProxyPairs()
		}
	}
	// Only a confirmed record says what is open already.
	var wasOpen []netip.AddrPort
	if a := s.Applied.Network; a != nil && !a.Unconfirmed {
		wasOpen = a.Pairs()
	}
	own, err := e.ownAddrs()
	if err != nil {
		return e.narrowHosts(ctx, s.HostPairs(), proxy, closed, wasOpen, err)
	}
	hosts, mine := vmruntime.WithoutOwn(s.HostPairs(), own)
	proxy, mineProxy := vmruntime.WithoutOwn(proxy, own)
	if mine = append(mine, mineProxy...); len(mine) > 0 {
		_, _ = fmt.Fprintf(stdout, "warning: %v is now an address of this computer and stays blocked.\n", mine)
	}
	closed = append(closed, mine...)
	guard := func() error {
		if len(hosts)+len(proxy) == 0 {
			return nil
		}
		return e.ensureWatch()
	}
	if err := guard(); err != nil {
		return e.narrowHosts(ctx, hosts, proxy, closed, wasOpen, err)
	}
	if err := e.pushAllowed(ctx, s, hosts, proxy, closed); err != nil {
		return notChanged(err)
	}
	// The watcher seen above may have been about to exit because nothing was open yet.
	if err := guard(); err != nil {
		return e.narrowHosts(ctx, hosts, proxy, closed, wasOpen, err)
	}
	_, _ = fmt.Fprintln(stdout, "Applied to the running VM.")
	if s.Proxy != nil {
		_, _ = fmt.Fprintln(stdout, "The VM's services send traffic for this host around the proxy after the next restart.")
	}
	return nil
}

func notChanged(err error) error {
	return fmt.Errorf("saved, but the running VM could not be changed and may keep its old list until you run `%[1]s vm restart`: %[2]w", cliProg, err)
}

// narrowHosts closes what has to be closed when the list cannot be guarded, and opens nothing that was
// not open before. It always returns an error, since the full change did not happen.
func (e *vmEnv) narrowHosts(ctx context.Context, hosts, proxy, closed, wasOpen []netip.AddrPort, cause error) error {
	s, err := e.load()
	if err != nil {
		return errors.Join(notChanged(err), cause)
	}
	keep := func(pairs []netip.AddrPort) []netip.AddrPort {
		return slices.DeleteFunc(slices.Clone(pairs), func(p netip.AddrPort) bool { return !slices.Contains(wasOpen, p) })
	}
	if err := e.pushAllowed(ctx, s, keep(hosts), keep(proxy), closed); err != nil {
		return errors.Join(notChanged(err), cause)
	}
	return fmt.Errorf("saved, and removed hosts are closed, but no new host was opened because the list cannot be guarded: %w", cause)
}

// pushAllowed replaces the list in the guest firewall. The record is widened first and narrowed
// last, so an isolation recheck in between never sees a host it does not expect. A failed change keeps
// the wide record, since the guest may have either list.
func (e *vmEnv) pushAllowed(ctx context.Context, s vmruntime.Settings, hosts, proxy, closed []netip.AddrPort) error {
	before := s.Applied.Network
	after := before.Next(hosts, proxy, closed)
	during := *after
	during.Hosts = slices.Concat(after.Hosts, before.Pairs())
	during.Unconfirmed = true
	record := func(n *vmruntime.AppliedNetwork) error {
		return e.updateSettings(func(cur *vmruntime.Settings) {
			if cur.Applied != nil {
				cur.Applied.Network = n
			}
		})
	}
	if err := record(&during); err != nil {
		return err
	}
	s.Shares, s.DockerSocket = s.Applied.Shares, s.Applied.DockerSocket
	if s.Applied.RecheckSec > 0 {
		s.RecheckSec = s.Applied.RecheckSec
	}
	opts := s.ToLima().Guest
	opts.Network = guest.Network{Allowed: after.Pairs()}
	script, err := guest.ApplyAllowedScript(opts, after.Revoked)
	if err == nil {
		_, err = e.runGuestScript(ctx, "lr-egress-", script)
	}
	if err != nil {
		return err
	}
	return record(after)
}

// openPairs is what the running VM may reach. Without a record of the start the stored list counts.
func openPairs(s vmruntime.Settings) []netip.AddrPort {
	if s.Applied == nil {
		return s.AllowedPairs()
	}
	return s.Applied.Network.Pairs()
}

// guardOwn closes private hosts whose address has become one of this computer's own, for example
// after a change of network. If the VM cannot be told, it is stopped. A busy VM is an error to retry.
func (e *vmEnv) guardOwn(ctx context.Context, stdout io.Writer) error {
	own, err := e.ownAddrs()
	if err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	if _, mine := vmruntime.WithoutOwn(openPairs(s), own); len(mine) == 0 {
		return nil
	}
	return e.exclusive("egress", func() error { return e.closeOwn(ctx, own, stdout) })
}

// closeOwn is guardOwn for callers that hold the lifecycle lock. It reads the settings again, since a
// command may just have changed the list or stopped the VM.
func (e *vmEnv) closeOwn(ctx context.Context, own []netip.Addr, stdout io.Writer) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	_, mine := vmruntime.WithoutOwn(openPairs(s), own)
	if len(mine) == 0 || e.confirmedStopped(ctx) {
		return nil
	}
	why := fmt.Sprintf("private host %v is now an address of this computer and could not be closed", mine)
	if s.Applied == nil {
		return e.stopUnsafe(ctx, why)
	}
	// A list that was never confirmed may hold removed hosts, so only stored ones are kept.
	named := s.HostPairs()
	hosts, _ := vmruntime.WithoutOwn(slices.DeleteFunc(slices.Clone(s.Applied.Network.Hosts), func(p netip.AddrPort) bool { return !slices.Contains(named, p) }), own)
	proxy, _ := vmruntime.WithoutOwn(s.Applied.Network.ProxyPairs, own)
	pctx, cancel := context.WithTimeout(ctx, vmPushTimeout)
	defer cancel()
	if err := e.pushAllowed(pctx, s, hosts, proxy, mine); err != nil {
		return e.stopUnsafe(ctx, why)
	}
	_, _ = fmt.Fprintf(stdout, "%s private host %v is now an address of this computer, so the VM was cut off from it. Run `%s vm egress refresh` or restart the VM once that has changed.\n", time.Now().UTC().Format(time.RFC3339), mine, cliProg)
	return nil
}

// runGuestScript copies a script into the guest and runs it as root.
func (e *vmEnv) runGuestScript(ctx context.Context, name, script string) ([]byte, error) {
	tmp, err := os.CreateTemp("", name+"*.sh")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.WriteString(script)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return nil, err
	}
	// A per run name, so two runs never read a half copied file.
	remote := "/tmp/" + name + strconv.FormatInt(time.Now().UnixNano(), 36) + ".sh"
	if _, err := e.runner.Run(ctx, "copy", tmp.Name(), vmInstance+":"+remote); err != nil {
		return nil, err
	}
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "bash", remote)
	_, _ = e.runner.Run(ctx, "shell", vmInstance, "--", "rm", "-f", remote)
	return out, err
}

// checkPrivateHosts runs before a boot. A changed DNS answer is reported, never followed.
func (e *vmEnv) checkPrivateHosts(ctx context.Context, s vmruntime.Settings, stdout io.Writer) error {
	if len(s.AllowedPairs()) == 0 {
		return nil
	}
	own, err := e.ownAddrs()
	if err != nil {
		return err
	}
	if err := s.CheckPins(own); err != nil {
		return err
	}
	hosts := slices.Clone(s.PrivateHosts)
	if s.Proxy != nil && len(s.Proxy.Pins) > 0 {
		hosts = append(hosts, s.Proxy.PrivateHost)
	}
	rctx, cancel := context.WithTimeout(ctx, vmResolveTimeout)
	defer cancel()
	for _, h := range hosts {
		now, err := vmruntime.Pin(rctx, h.Host, e.resolve, own)
		switch {
		case err != nil:
			_, _ = fmt.Fprintf(stdout, "warning: private host %v. Its saved addresses stay in use.\n", err)
		case !slices.Equal(now, h.Pins):
			_, _ = fmt.Fprintf(stdout, "warning: %s now has addresses %v but the VM may only reach %v. If you expected this, run `%s vm egress refresh`.\n", h, now, h.Pins, cliProg)
		}
	}
	return nil
}
