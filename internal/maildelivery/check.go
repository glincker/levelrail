package maildelivery

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/mailrecords"
	"github.com/glincker/levelrail/kit/netguard"
)

// Check states. Unknown means the check ran and could not tell; skipped means it does not apply.
const (
	StatusPass    = "pass"
	StatusWarn    = "warn"
	StatusFail    = "fail"
	StatusUnknown = "unknown"
	StatusSkipped = "skipped"
)

// Check ids. The DNS record ids match the ones of mailrecords.
const (
	CheckPort25      = "port25"
	CheckReverse     = "reverse_name"
	CheckBlockList   = "block_list"
	mailReverseID    = "fcrdns"
	smtpPort         = "25"
	maxGreetingBytes = 512
)

// RecordCheckIDs are the ids Domain reports.
func RecordCheckIDs() []string { return append(slices.Clone(recordChecks), CheckReverse) }

// recordChecks are the mail records a receiver judges a sender by.
var recordChecks = []string{"mx", "spf", "dkim", "dmarc"}

// Check is one result. Target is what was looked at, Set the exact value to put in place.
type Check struct {
	ID      string `json:"id"`
	Target  string `json:"target"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Value   string `json:"value,omitempty"`
	Set     string `json:"set,omitempty"`
	Where   string `json:"where,omitempty"`
	// Fixable is set when the DNS plan can put the record right.
	Fixable bool `json:"-"`
}

// bad is a result somebody has to act on.
func (c Check) bad() bool { return c.Status == StatusFail || c.Fixable }

func (c Check) key() string { return c.ID + "|" + c.Target }

// lookupFailed separates "DNS did not answer" from "there is no such record".
func lookupFailed(err error) bool {
	// ref: 663ea6922d88
	if err == nil {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return !dnsErr.IsNotFound
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// watched notes lookups that failed, so a DNS outage is never read as a missing record.
type watched struct {
	mailrecords.Resolver
	mu     sync.Mutex
	failed bool
}

func (w *watched) note(err error) {
	if lookupFailed(err) {
		w.mu.Lock()
		w.failed = true
		w.mu.Unlock()
	}
}

func (w *watched) LookupTXT(ctx context.Context, name string) ([]string, error) {
	v, err := w.Resolver.LookupTXT(ctx, name)
	w.note(err)
	return v, err
}

func (w *watched) LookupCNAME(ctx context.Context, name string) (string, error) {
	v, err := w.Resolver.LookupCNAME(ctx, name)
	w.note(err)
	return v, err
}

func (w *watched) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	v, err := w.Resolver.LookupMX(ctx, name)
	w.note(err)
	return v, err
}

func (w *watched) LookupHost(ctx context.Context, host string) ([]string, error) {
	v, err := w.Resolver.LookupHost(ctx, host)
	w.note(err)
	return v, err
}

func (w *watched) LookupAddr(ctx context.Context, addr string) ([]string, error) {
	v, err := w.Resolver.LookupAddr(ctx, addr)
	w.note(err)
	return v, err
}

// Sender is a sending domain with what its records have to say.
type Sender struct {
	Domain   string
	MailHost string
	Selector string
	// PublicKey is the DKIM key the mail server signs with, base64.
	PublicKey string
	// IPs are the public addresses mail leaves from.
	IPs []netip.Addr
	// Relay is true when a relay sends the mail, so SPF has to name the relay and not this server.
	Relay bool
}

// Domain checks the mail records of one sending domain and the reverse name of the mail host.
func Domain(ctx context.Context, r mailrecords.Resolver, s Sender) []Check {
	w := &watched{Resolver: r}
	rep, err := mailrecords.Check(ctx, w, s.Domain, mailrecords.Expect{MailHost: s.MailHost, DKIMSelector: s.Selector})
	if err != nil {
		return []Check{{ID: "mx", Target: s.Domain, Status: StatusUnknown, Message: "This domain name could not be checked."}}
	}
	var out []Check
	for _, it := range rep.Items {
		c := Check{ID: it.ID, Target: s.Domain, Status: it.Status, Message: PlainText(it.Message), Value: PlainText(it.Value)}
		switch {
		case it.ID == mailReverseID:
			c.ID, c.Target, c.Value = CheckReverse, cmp.Or(it.Value, s.MailHost), ""
			if it.Status == mailrecords.StatusFail && it.Value != "" {
				c.Set, c.Where = s.MailHost, rep.PTRHint
			}
		case !slices.Contains(recordChecks, it.ID):
			continue
		}
		if c.Status != StatusPass && w.failed {
			c.Status, c.Message, c.Set, c.Where = StatusUnknown, "DNS did not answer, so this could not be checked.", "", ""
		}
		switch {
		case c.Status == StatusUnknown:
		case c.ID == "spf" && c.Status != StatusFail && !s.Relay:
			c = checkSPFAllows(ctx, r, c, s.IPs)
		case c.ID == "dkim" && c.Status != StatusFail && s.Selector != "" && s.PublicKey != "":
			c = checkDKIMKey(ctx, r, c, s)
		}
		c.Fixable = c.Fixable || (c.Status == StatusFail && c.ID != CheckReverse)
		if it.TooManyLookups && c.Status == StatusFail {
			// The plan only adds terms, so it cannot make a record shorter.
			c.Fixable = false
			c.Message += " This has to be shortened by hand: only the owner of the domain knows which senders are still in use."
		}
		out = append(out, c)
	}
	return out
}

// checkSPFAllows asks whether the record lets the server's own addresses send.
func checkSPFAllows(ctx context.Context, r mailrecords.Resolver, c Check, ips []netip.Addr) Check {
	if len(ips) == 0 {
		c.Status, c.Message = StatusUnknown, "The mail host has no public address, so whether SPF allows this server is not known."
		return c
	}
	unsure := ""
	for _, ip := range ips {
		w := spfWalk{r: r, ip: ip.Unmap()}
		switch w.eval(ctx, c.Target) {
		case spfDenied:
			c.Status, c.Fixable = StatusWarn, true
			c.Message = "The SPF record does not allow this server (" + ip.String() + ") to send for the domain."
			return c
		case spfUnsure:
			unsure = ip.String()
		}
	}
	if unsure != "" {
		c.Status, c.Message = StatusUnknown, "A part of the SPF record could not be read, so whether it allows this server ("+unsure+") is not known."
	}
	return c
}

// checkDKIMKey compares the published key with the one the server signs with.
func checkDKIMKey(ctx context.Context, r mailrecords.Resolver, c Check, s Sender) Check {
	txts, err := r.LookupTXT(ctx, s.Selector+"._domainkey."+s.Domain)
	if lookupFailed(err) {
		c.Status, c.Message = StatusUnknown, "DNS did not answer, so the DKIM key could not be compared."
		return c
	}
	if len(txts) == 0 {
		// Delegated by CNAME: the key itself was not readable.
		c.Status, c.Message = StatusUnknown, "The DKIM key could not be read, so it was not compared with the one this server signs with."
		return c
	}
	if !sameKey(dkimKeyOf(strings.Join(txts, "")), s.PublicKey) {
		c.Status, c.Message = StatusFail, "The DKIM key in DNS is not the one this server signs with, so receivers refuse the signature."
	}
	return c
}

func dkimKeyOf(record string) string {
	for part := range strings.SplitSeq(record, ";") {
		if k, v, ok := strings.Cut(part, "="); ok && strings.EqualFold(strings.TrimSpace(k), "p") {
			return v
		}
	}
	return ""
}

// sameKey compares the key bytes. Ed25519 keys are published bare but may be held in their longer PKIX form.
func sameKey(a, b string) bool {
	ka, okA := keyBytes(a)
	kb, okB := keyBytes(b)
	return okA && okB && bytes.Equal(ka, kb)
}

func keyBytes(s string) ([]byte, bool) {
	raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	if pub, err := x509.ParsePKIXPublicKey(raw); err == nil {
		if k, ok := pub.(ed25519.PublicKey); ok {
			return k, true
		}
	}
	return raw, true
}

// Probe connects to receiving mail servers. Dial is replaced in tests.
type Probe struct {
	Resolver mailrecords.Resolver
	Dial     func(ctx context.Context, network, address string) (net.Conn, error)
	Timeout  time.Duration
}

// attempt is how one connection to a receiving server went.
type attempt struct {
	check  Check
	addr   netip.Addr
	failed connectFailure
}

type connectFailure int

const (
	connected connectFailure = iota
	timedOut
	refused
	unreachable
	otherFailure
	notTried
)

// Port25 connects to the mail server of a queued domain, reads the greeting,
// says QUIT and never offers a message. One slow receiver says nothing about
// this server, so when the first one fails the others are tried too.
func (p Probe) Port25(ctx context.Context, domains []string) Check {
	if len(domains) == 0 {
		return Check{ID: CheckPort25, Status: StatusSkipped, Message: "No mail is waiting, so there is no receiving server to test with."}
	}
	tries := make([]attempt, len(domains))
	tries[0] = p.try(ctx, domains[0])
	if tries[0].failed != connected {
		var wg sync.WaitGroup
		for i := 1; i < len(domains); i++ {
			wg.Go(func() { tries[i] = p.try(ctx, domains[i]) })
		}
		wg.Wait()
	} else {
		tries = tries[:1]
	}
	return port25Verdict(tries, ctx.Err() != nil)
}

func port25Verdict(tries []attempt, outOfTime bool) Check {
	tried, slow := map[netip.Addr]bool{}, map[netip.Addr]bool{}
	var answered, failed *attempt
	for i := range tries {
		t := &tries[i]
		switch t.failed {
		case connected:
			if answered == nil || (answered.check.Status != StatusPass && t.check.Status == StatusPass) {
				answered = t
			}
			continue
		case notTried:
			continue
		case timedOut:
			slow[t.addr] = true
		}
		tried[t.addr] = true
		if failed == nil {
			failed = t
		}
	}
	switch {
	case answered != nil:
		return answered.check
	case outOfTime:
		return Check{ID: CheckPort25, Status: StatusUnknown, Message: "The check ran out of time before port 25 was tested."}
	case failed == nil:
		return tries[0].check
	case len(slow) >= 2:
		return Check{ID: CheckPort25, Target: failed.check.Target, Status: StatusFail,
			Message: fmt.Sprintf("%d receiving servers did not answer on port 25 in time, and none could be reached. Most often the server host blocks outgoing port 25.", len(slow)),
			Where:   "Ask the company that hosts this server to open outgoing port 25, or send through a relay."}
	}
	c := failed.check
	c.Status = StatusWarn
	if len(tried) < 2 {
		c.Status = StatusUnknown
		c.Message += " Only one receiving server could be tried, so whether port 25 is blocked here is not known."
	}
	return c
}

func (p Probe) try(ctx context.Context, domain string) attempt {
	d := strings.ToLower(domain)
	c := Check{ID: CheckPort25, Target: PlainText(d), Status: StatusUnknown}
	if mailrecords.ValidHost(d) != nil {
		c.Message = "This receiving domain cannot be used for the port 25 test."
		return attempt{check: c, failed: notTried}
	}
	host, addrs, err := p.target(ctx, d)
	if err != nil {
		c.Message = "The mail server of " + d + " could not be found, so port 25 was not tested."
		return attempt{check: c, failed: notTried}
	}
	if len(addrs) == 0 {
		c.Message = "The mail server of " + d + " has no public address, so nothing was contacted."
		return attempt{check: c, failed: notTried}
	}
	c, failed := p.connect(ctx, c, host, addrs[0])
	return attempt{check: c, addr: addrs[0], failed: failed}
}

// target resolves the first mail server of domain to public addresses. The
// address itself is dialed later, so a second lookup cannot swap it.
func (p Probe) target(ctx context.Context, domain string) (string, []netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	host := domain
	mx, err := p.Resolver.LookupMX(ctx, domain)
	if lookupFailed(err) {
		return "", nil, err
	}
	if len(mx) > 0 {
		host = strings.TrimSuffix(strings.ToLower(mx[0].Host), ".")
	}
	if err := mailrecords.ValidHost(host); err != nil {
		return "", nil, err
	}
	ips, err := p.Resolver.LookupHost(ctx, host)
	if err != nil {
		return "", nil, err
	}
	var v4, v6 []netip.Addr
	for _, s := range ips {
		a, err := netip.ParseAddr(s)
		switch {
		case err != nil || netguard.IsBlocked(a):
		case a.Unmap().Is4():
			v4 = append(v4, a.Unmap())
		default:
			v6 = append(v6, a)
		}
	}
	return host, append(v4, v6...), nil
}

func (p Probe) connect(ctx context.Context, c Check, host string, addr netip.Addr) (Check, connectFailure) {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	c.Value = host
	conn, err := p.Dial(ctx, "tcp", net.JoinHostPort(addr.String(), smtpPort))
	if err != nil {
		var ne net.Error
		const rejectNote = " Some server hosts also block port 25 this way."
		switch {
		case errors.Is(err, syscall.ECONNREFUSED):
			c.Message = host + " refused the connection on port 25." + rejectNote
			return c, refused
		case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
			c.Message = "There is no network route to " + host + " on port 25." + rejectNote
			return c, unreachable
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
			c.Message = host + " did not answer on port 25 in time."
			return c, timedOut
		}
		c.Message = "The connection to " + host + " on port 25 failed."
		return c, otherFailure
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	line, err := bufio.NewReader(io.LimitReader(conn, maxGreetingBytes)).ReadString('\n')
	if err != nil && line == "" {
		c.Status, c.Message = StatusWarn, host+" accepted the connection on port 25 but sent no greeting."
		return c, connected
	}
	_, _ = io.WriteString(conn, "QUIT\r\n")
	if !strings.HasPrefix(line, "220") {
		c.Status, c.Message = StatusWarn, "Port 25 is open, but "+host+" does not accept mail from this server: "+PlainText(line)
		return c, connected
	}
	c.Status, c.Message = StatusPass, "Port 25 is open: "+host+" answered."
	return c, connected
}

// BlockList asks one DNS block list about an IPv4 address.
func BlockList(ctx context.Context, r mailrecords.Resolver, list, ip string) Check {
	c := Check{ID: CheckBlockList, Target: list, Value: ip, Status: StatusUnknown}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Unmap().Is4() || netguard.IsBlocked(addr) {
		c.Message = "Only public IPv4 addresses can be looked up."
		return c
	}
	b := addr.Unmap().As4()
	answers, err := r.LookupHost(ctx, fmt.Sprintf("%d.%d.%d.%d.%s", b[3], b[2], b[1], b[0], list))
	if lookupFailed(err) {
		c.Message = "The list did not answer."
		return c
	}
	if err != nil || len(answers) == 0 {
		c.Status, c.Message = StatusPass, ip+" is not on "+list+"."
		return c
	}
	for _, a := range answers {
		if listedCode(a) {
			c.Status, c.Message = StatusFail, fmt.Sprintf("%s is on %s (answer %s).", ip, list, PlainText(a))
			c.Where = "Ask " + list + " to remove the address, after the reason is fixed."
			return c
		}
	}
	c.Message = fmt.Sprintf("%s refused the question or gave an answer Levelrail does not know (%s).", list, PlainText(answers[0]))
	return c
}

// listedCode accepts only the documented "listed" answers 127.0.0.2 to 127.0.0.11.
// 127.255.255.x is how large lists refuse public resolvers, and must not read as listed.
func listedCode(answer string) bool {
	a, err := netip.ParseAddr(answer)
	if err != nil || !a.Unmap().Is4() {
		return false
	}
	b := a.Unmap().As4()
	return b[0] == 127 && b[1] == 0 && b[2] == 0 && b[3] >= 2 && b[3] <= 11
}

// Watch remembers which checks were right, so a later failure is news. The zero value is ready.
type Watch struct {
	good  map[string]bool
	wrong map[string]Check
}

// Observe takes the newest checks. An unknown result changes nothing. covered
// are the check ids this run looked at in full: of those, a result that is
// missing now is about something that no longer exists.
func (w *Watch) Observe(checks []Check, covered ...string) {
	if w.good == nil {
		w.good, w.wrong = map[string]bool{}, map[string]Check{}
	}
	seen := map[string]bool{}
	for _, c := range checks {
		k := c.key()
		seen[k] = true
		switch {
		case c.Status == StatusPass:
			w.good[k] = true
			delete(w.wrong, k)
		case c.bad():
			w.wrong[k] = c
		}
	}
	for k, c := range w.wrong {
		if !seen[k] && slices.Contains(covered, c.ID) {
			delete(w.wrong, k)
			delete(w.good, k)
		}
	}
}

// Broken lists checks that were right before and are wrong now.
func (w *Watch) Broken() []Check {
	return slices.DeleteFunc(w.Wrong(), func(c Check) bool { return !w.good[c.key()] })
}

// Wrong lists every check that is wrong now.
func (w *Watch) Wrong() []Check {
	out := make([]Check, 0, len(w.wrong))
	for _, c := range w.wrong {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Check) int { return strings.Compare(a.key(), b.key()) })
	return out
}
