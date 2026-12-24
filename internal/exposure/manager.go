package exposure

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

const (
	dockerUserChain = "DOCKER-USER"
	tagInfix        = "exposure:"
	binV4           = "iptables"
	binV6           = "ip6tables"
)

// ErrLockout is wrapped when a restriction would cut off a port the
// platform or the operator's SSH session needs.
var ErrLockout = errors.New("exposure: restriction would lock out a required port")

// Runner executes a command, abstracted so tests never touch a real firewall.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

func realRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:gosec // name is the fixed literal iptables; args are validated ports, CIDRs and a tag
}

// Restriction is a desired allow-list for one published port.
type Restriction struct {
	Port     int      `json:"port"`
	Protocol string   `json:"protocol"`
	Allow    []string `json:"allow"`
}

// Plan is the exact rule set a restriction produces.
type Plan struct {
	Commands []string `json:"commands"`
	// IPv6Commands mirror the drop into ip6tables where the host has it.
	IPv6Commands []string `json:"ipv6_commands,omitempty"`
	Drops        string   `json:"drops"`
	Tag          string   `json:"tag"`
	// Persistence says plainly how long the rules last.
	Persistence string `json:"persistence"`
}

// Manager reads and edits the DOCKER-USER chain, touching only rules that
// carry its own comment tag.
type Manager struct {
	prefix    string
	protected []int
	run       Runner
	// run6 drives ip6tables; nil means this manager never touches IPv6 rules.
	run6     Runner
	lookPath func(string) (string, error)
	goos     string

	// sshProbe lists the ports sshd listens on; nil means none are detected.
	sshProbe func(context.Context) []int
	pend     pendingState
}

var liveProtected atomic.Pointer[func() []int]

// SetLiveProtected adds ports from a live setting to the ones every Manager was built with.
func SetLiveProtected(fn func() []int) { liveProtected.Store(&fn) }

func (m *Manager) protectedNow() []int {
	out := slices.Clone(m.protected)
	if fn := liveProtected.Load(); fn != nil {
		out = append(out, (*fn)()...)
	}
	return out
}

// NewManager builds a Manager over the real iptables binary. protected lists
// ports that must never be restricted (control plane, ingress, SSH).
func NewManager(prefix string, protected []int) *Manager {
	m := &Manager{prefix: prefix, protected: protected, run: realRunner, run6: realRunner, lookPath: exec.LookPath, goos: runtime.GOOS}
	m.sshProbe = m.probeSSHPorts
	return m
}

// NewFakeManager builds a Manager over fake seams for tests.
func NewFakeManager(prefix string, protected []int, run Runner, lookPath func(string) (string, error), goos string) *Manager {
	return &Manager{prefix: prefix, protected: protected, run: run, lookPath: lookPath, goos: goos}
}

// SetIPv6Runner lets tests drive a fake ip6tables; fakes default to none.
func (m *Manager) SetIPv6Runner(run Runner) { m.run6 = run }

func (m *Manager) runner(bin string) Runner {
	if bin == binV6 {
		return m.run6
	}
	return m.run
}

// Unsupported reports a platform that has no DOCKER-USER chain at all, as opposed to one that failed to answer.
func (m *Manager) Unsupported() bool { return m.goos != "linux" }

// Prefix returns the rule comment prefix this manager owns.
func (m *Manager) Prefix() string { return m.prefix }

func (m *Manager) tag(proto string, port int) string {
	return m.prefix + tagInfix + proto + "/" + strconv.Itoa(port)
}

// ReadChain reads DOCKER-USER, reporting why it could not when it cannot.
// A readable IPv4 chain carries the IPv6 chain read alongside it.
func (m *Manager) ReadChain(ctx context.Context) Chain {
	c := m.readFamily(ctx, binV4)
	if c.Readable {
		v6 := m.readFamily(ctx, binV6)
		c.IPv6 = &v6
	}
	return c
}

func (m *Manager) readFamily(ctx context.Context, bin string) Chain {
	if m.goos != "linux" {
		return Chain{Reason: "this host is not Linux, so the DOCKER-USER chain is not visible from here"}
	}
	run := m.runner(bin)
	if run == nil {
		return Chain{Reason: bin + " is not available to this manager"}
	}
	if _, err := m.lookPath(bin); err != nil {
		if bin == binV6 {
			return Chain{Reason: "ip6tables is not installed here, so IPv6 traffic to published ports is not filtered"}
		}
		return Chain{Reason: "iptables is not installed here (Docker may be using its nftables mode)"}
	}
	out, err := run(ctx, bin, "-w", "-S", dockerUserChain)
	if err != nil {
		switch {
		case bin == binV6 && isIPv6Off(out):
			return Chain{IPv6Off: true, Reason: "IPv6 is turned off in this kernel"}
		case isMissingChain(out) && bin == binV6:
			return Chain{NoChain: true, Reason: "the IPv6 DOCKER-USER chain does not exist here (Docker is not managing ip6tables), so IPv6 traffic to published ports is not filtered"}
		case isMissingChain(out):
			return Chain{NoChain: true, Reason: noChainReason}
		}
		return Chain{Reason: "could not read the " + bin + " DOCKER-USER chain: " + oneLine(out, err)}
	}
	return ParseChain(string(out))
}

// isIPv6Off recognises ip6tables failing because the kernel has no IPv6 stack.
func isIPv6Off(out []byte) bool {
	s := strings.ToLower(string(out))
	return strings.Contains(s, "address family not supported") || strings.Contains(s, "can't initialize ip6tables")
}

// noChainReason keeps the "uses nftables" wording the exposure controller
// matches on to log this once at info level.
const noChainReason = "the DOCKER-USER chain does not exist here: this engine uses nftables (for example Podman with netavark), so iptables allow-lists cannot be applied"

// isMissingChain recognises iptables and iptables-nft saying the chain is absent.
func isMissingChain(out []byte) bool {
	s := strings.ToLower(string(out))
	return strings.Contains(s, "no chain/target/match") || strings.Contains(s, "no such chain")
}

func oneLine(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if s == "" {
		s = err.Error()
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// Normalize validates a restriction and returns it in canonical form.
func (m *Manager) Normalize(r Restriction) (Restriction, error) {
	if r.Port < 1 || r.Port > 65535 {
		return r, errors.New("port must be between 1 and 65535")
	}
	if r.Protocol == "" {
		r.Protocol = "tcp"
	}
	if r.Protocol != "tcp" && r.Protocol != "udp" {
		return r, errors.New("protocol must be tcp or udp")
	}
	if slices.Contains(m.protectedNow(), r.Port) {
		return r, fmt.Errorf("%w: port %d is used by the control plane, its agents, ingress or SSH", ErrLockout, r.Port)
	}
	if len(r.Allow) == 0 {
		return r, errors.New("allow at least one source, an empty allow-list would block everyone")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(r.Allow))
	for _, a := range r.Allow {
		c, err := canonicalSource(a)
		if err != nil {
			return r, err
		}
		if c == "0.0.0.0/0" {
			return r, errors.New("0.0.0.0/0 allows everyone, which is not a restriction")
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	slices.Sort(out)
	r.Allow = out
	return r, nil
}

func canonicalSource(s string) (string, error) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		if p.Addr().Is6() {
			return "", fmt.Errorf("%q is IPv6, only IPv4 sources are supported by the DOCKER-USER rules", s)
		}
		return p.Masked().String(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return "", fmt.Errorf("%q is not a valid IPv4 address or CIDR", s)
	}
	return netip.PrefixFrom(a, 32).String(), nil
}

type ruleSpec struct {
	source string
	target string
}

// specs lists the rules for one family. Allow-lists hold IPv4 sources only,
// so the IPv6 set is the bare drop and no IPv6 client gets past it.
func (m *Manager) specs(r Restriction, bin string) []ruleSpec {
	if bin == binV6 {
		return []ruleSpec{{"", targetDrop}}
	}
	out := make([]ruleSpec, 0, len(r.Allow)+1)
	for _, a := range r.Allow {
		out = append(out, ruleSpec{a, targetReturn})
	}
	return append(out, ruleSpec{"", targetDrop})
}

// insertArgs inserts s at 1-based position pos, so a rule set lands in order
// at the top of the chain.
func (m *Manager) insertArgs(r Restriction, s ruleSpec, pos int) []string {
	args := []string{"-w", "-I", dockerUserChain, strconv.Itoa(pos), "-p", r.Protocol,
		"-m", "conntrack", "--ctorigdstport", strconv.Itoa(r.Port), "--ctdir", "ORIGINAL"}
	if s.source != "" {
		args = append(args, "-s", s.source)
	}
	return append(args, "-m", "comment", "--comment", m.tag(r.Protocol, r.Port), "-j", s.target)
}

// Plan renders the exact commands Apply would run, in execution order.
func (m *Manager) Plan(r Restriction) (Plan, error) {
	r, err := m.Normalize(r)
	if err != nil {
		return Plan{}, err
	}
	render := func(bin string) []string {
		var cmds []string
		for i, sp := range m.specs(r, bin) {
			cmds = append(cmds, bin+" "+strings.Join(m.insertArgs(r, sp, i+1), " "))
		}
		return cmds
	}
	return Plan{
		Commands:     render(binV4),
		IPv6Commands: render(binV6),
		Tag:          m.tag(r.Protocol, r.Port),
		Drops: fmt.Sprintf("New connections to published port %d/%s from any address except %s are dropped, including from the internet. Over IPv6 every new connection to the port is dropped where Docker manages ip6tables; where it does not, the port page marks the restriction as IPv4 only. Connections already allowed, other ports, and traffic from this host itself are unchanged.",
			r.Port, r.Protocol, strings.Join(r.Allow, ", ")),
		Persistence: "Held in the kernel only. The control plane stores the restriction and re-applies it on its reconcile loop and after a reboot or Docker restart while the control plane runs on this host.",
	}, nil
}

func (m *Manager) tagged(c Chain, tag string) []ChainRule {
	var out []ChainRule
	for _, r := range c.Rules {
		if r.Comment == tag {
			out = append(out, r)
		}
	}
	return out
}

func inSync(have []ChainRule, want []ruleSpec) bool {
	if len(have) != len(want) {
		return false
	}
	for i, h := range have {
		if h.Target != want[i].target || h.Source != want[i].source {
			return false
		}
	}
	return true
}

func (m *Manager) deleteRules(ctx context.Context, bin string, rules []ChainRule) error {
	for _, r := range rules {
		args := append([]string{"-w", "-D", dockerUserChain}, splitQuoted(r.Raw)...)
		if out, err := m.runner(bin)(ctx, bin, args...); err != nil {
			return fmt.Errorf("exposure: delete rule %q: %s: %w", r.Raw, oneLine(out, err), err)
		}
	}
	return nil
}

// taggedPositions returns the 1-based chain positions of the rules carrying tag.
func taggedPositions(c Chain, tag string) []int {
	var out []int
	for i, r := range c.Rules {
		if r.Comment == tag {
			out = append(out, i+1)
		}
	}
	return out
}

// deletePositions deletes rules by chain position, highest first so the
// remaining positions stay valid, and reports every failure.
func (m *Manager) deletePositions(ctx context.Context, bin string, positions []int) error {
	var errs []error
	for _, pos := range slices.Backward(positions) {
		if out, err := m.runner(bin)(ctx, bin, "-w", "-D", dockerUserChain, strconv.Itoa(pos)); err != nil {
			errs = append(errs, fmt.Errorf("exposure: delete rule %d: %s: %w", pos, oneLine(out, err), err))
		}
	}
	return errors.Join(errs...)
}

// Apply installs the restriction idempotently and reports whether anything changed.
// The new rules go in above the old ones before the old ones are deleted, so the
// port always has a complete rule set in front of it.
func (m *Manager) Apply(ctx context.Context, r Restriction) (changed bool, err error) {
	r, err = m.Normalize(r)
	if err != nil {
		return false, err
	}
	chain := m.ReadChain(ctx)
	if !chain.Readable {
		return false, fmt.Errorf("exposure: cannot apply: %s", chain.Reason)
	}
	changed, err = m.applyFamily(ctx, binV4, chain, r)
	// No ip6tables, no IPv6 chain or IPv6 off is not a failure; the audit reports it.
	if err != nil || chain.IPv6 == nil || !chain.IPv6.Readable {
		return changed, err
	}
	changed6, err := m.applyFamily(ctx, binV6, *chain.IPv6, r)
	return changed || changed6, err
}

func (m *Manager) applyFamily(ctx context.Context, bin string, chain Chain, r Restriction) (bool, error) {
	run := m.runner(bin)
	tag := m.tag(r.Protocol, r.Port)
	have := m.tagged(chain, tag)
	want := m.specs(r, bin)
	if inSync(have, want) {
		return false, nil
	}
	n := len(want)
	// A complete new set already sits on top when an earlier pass was cut short
	// before its cleanup, so only the leftovers need to go.
	if len(have) < n || !inSync(have[:n], want) {
		for i, sp := range want {
			if out, err := run(ctx, bin, m.insertArgs(r, sp, i+1)...); err != nil {
				// Drop what this pass added; the previous rules are still below it.
				rollback := make([]int, i)
				for j := range rollback {
					rollback[j] = j + 1
				}
				err = fmt.Errorf("exposure: insert %s rule for %d/%s: %s: %w", bin, r.Port, r.Protocol, oneLine(out, err), err)
				if rbErr := m.deletePositions(ctx, bin, rollback); rbErr != nil {
					err = errors.Join(err, rbErr)
				}
				return true, err
			}
		}
		chain = m.readFamily(ctx, bin)
		if !chain.Readable {
			return true, fmt.Errorf("exposure: new rules are in place but stale ones were not removed: %s", chain.Reason)
		}
		have = m.tagged(chain, tag)
		if len(have) < n || !inSync(have[:n], want) {
			return true, fmt.Errorf("exposure: new rules for %d/%s are in place but the chain changed underneath, stale rules were left for the next pass", r.Port, r.Protocol)
		}
	}
	return true, m.deletePositions(ctx, bin, taggedPositions(chain, tag)[n:])
}

// Remove deletes the rules this manager tagged for a port, and nothing else.
func (m *Manager) Remove(ctx context.Context, port int, proto string) error {
	if proto == "" {
		proto = "tcp"
	}
	chain := m.ReadChain(ctx)
	if !chain.Readable {
		return fmt.Errorf("exposure: cannot remove: %s", chain.Reason)
	}
	tag := m.tag(proto, port)
	err := m.deleteRules(ctx, binV4, m.tagged(chain, tag))
	if chain.IPv6 != nil && chain.IPv6.Readable {
		err = errors.Join(err, m.deleteRules(ctx, binV6, m.tagged(*chain.IPv6, tag)))
	}
	return err
}

// SyncResult counts what one Sync pass changed.
type SyncResult struct {
	Applied int
	Removed int
	Errors  []string
}

// Sync converges the chain to want: it applies every restriction and removes
// tagged rules whose restriction no longer exists.
func (m *Manager) Sync(ctx context.Context, want []Restriction) SyncResult {
	var res SyncResult
	chain := m.ReadChain(ctx)
	if !chain.Readable {
		// Nothing to enforce means a missing chain is not worth reporting.
		if chain.NoChain && len(want) == 0 && len(m.Pending()) == 0 {
			return res
		}
		res.Errors = append(res.Errors, chain.Reason)
		return res
	}
	wanted := map[string]bool{}
	for _, w := range want {
		n, err := m.Normalize(w)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%d/%s: %v", w.Port, w.Protocol, err))
			continue
		}
		wanted[m.tag(n.Protocol, n.Port)] = true
		if m.isPending(n.Protocol, n.Port) {
			continue
		}
		changed, err := m.Apply(ctx, n)
		switch {
		case err != nil:
			res.Errors = append(res.Errors, fmt.Sprintf("%d/%s: %v", n.Port, n.Protocol, err))
		case changed:
			res.Applied++
		}
	}
	// A trial rule is not stored, but a flushed chain must not leave it undone
	// for the rest of its window.
	for _, c := range m.Pending() {
		changed, err := m.reassertPending(ctx, c)
		switch {
		case err != nil:
			res.Errors = append(res.Errors, fmt.Sprintf("%d/%s: %v", c.Port, c.Protocol, err))
		case changed:
			res.Applied++
		}
	}
	stale := map[string]bool{}
	rules := chain.Rules
	if chain.IPv6 != nil && chain.IPv6.Readable {
		rules = append(slices.Clone(rules), chain.IPv6.Rules...)
	}
	for _, r := range rules {
		if strings.HasPrefix(r.Comment, m.prefix+tagInfix) && !wanted[r.Comment] && !m.isPendingTag(r.Comment) {
			stale[r.Comment] = true
		}
	}
	for tag := range stale {
		proto, portStr, _ := strings.Cut(strings.TrimPrefix(tag, m.prefix+tagInfix), "/")
		port, err := strconv.Atoi(portStr)
		if err != nil {
			continue
		}
		if err := m.Remove(ctx, port, proto); err != nil {
			res.Errors = append(res.Errors, err.Error())
			continue
		}
		res.Removed++
	}
	return res
}

// reassertPending re-applies a trial rule unless it was confirmed or rolled
// back while waiting for the port lock.
func (m *Manager) reassertPending(ctx context.Context, c Change) (bool, error) {
	key := pendingKey(c.Protocol, c.Port)
	lock := m.pend.portLock(key)
	lock.Lock()
	defer lock.Unlock()
	if !m.isPending(c.Protocol, c.Port) {
		return false, nil
	}
	return m.Apply(ctx, Restriction{Port: c.Port, Protocol: c.Protocol, Allow: c.Allow})
}
