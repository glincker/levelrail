package maildelivery

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/mail"
	"github.com/glincker/levelrail/internal/mailrecords"
)

// Answers as large mail hosts and common servers write them.
func TestExplainRealAnswers(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string]string{
		"transient: 421 4.7.23 The IP address sending this message does not have a PTR record setup, or the corresponding forward DNS entry does not match":               CauseReverseName,
		"permanent: 550 5.7.25 The IP address sending this message does not have a PTR record":                                                                            CauseReverseName,
		"permanent: 550 5.7.26 Your email has been blocked because the sender is unauthenticated. Gmail requires all senders to authenticate":                             CauseSPF,
		"permanent: 550 5.7.26 Unauthenticated email from example.com is not accepted due to domain's DMARC policy":                                                       CauseDMARC,
		"permanent: 550 5.7.509 Access denied, sending domain [example.com] does not pass DMARC verification":                                                             CauseDMARC,
		"permanent: 550 5.7.1 Unfortunately, messages from [198.51.100.7] weren't sent. Please contact your ISP since part of their network is on our block list (S3150)": CauseBlockList,
		"permanent: 554 5.7.1 Service unavailable; Client host [198.51.100.7] blocked using zen.spamhaus.org":                                                             CauseBlockList,
		"transient: 451 4.7.1 Greylisted, please try again in 300 seconds":                                                                                                CauseGreylist,
		"permanent: 550 5.1.1 The email account that you tried to reach does not exist":                                                                                   CauseUnknownAddress,
		"permanent: 550 5.1.10 RESOLVER.ADR.RecipientNotFound; Recipient not found by SMTP address lookup":                                                                CauseUnknownAddress,
		"transient: 450 4.1.1 Recipient address rejected: User unknown in virtual mailbox table":                                                                          CauseUnknownAddress,
		"transient: 452 4.2.2 The email account that you tried to reach is over quota":                                                                                    CauseMailboxFull,
		"transient: 421 4.7.28 Gmail has detected an unusual rate of unsolicited mail originating from your IP address":                                                   CauseRateLimit,
		"dial tcp 198.51.100.7:25: i/o timeout":                                                CausePort25,
		"tls: failed to verify certificate: x509: certificate has expired or is not yet valid": CauseCertificate,
		"permanent: 554 5.0.0 Transaction failed":                                              CauseUnknown,
		"": CauseUnknown,
		"permanent: 550 Requested action not taken: mailbox unavailable, bad reputation": CauseUnknown,
		"permanent: 550 5.1.0 Requested action not taken: mailbox unavailable":           CauseUnknownAddress,
		"transient: 450 4.1.8 Sender address rejected: Domain does not exist":            CauseUnknown,
	} {
		if got := Explain(answer); got != want {
			t.Errorf("Explain(%q) = %s, want %s", answer, got, want)
		}
	}
}

func TestGroupQueueCountsOnlyFailedMail(t *testing.T) {
	t.Parallel()
	now := time.Now()
	q := GroupQueue([]mail.QueueEntry{
		{ID: 1, RecipientDomain: "a.example", Queued: now},
		{ID: 2, RecipientDomain: "a.example", Queued: now, Attempts: 1, Sending: true},
		{ID: 3, RecipientDomain: "a.example", Queued: now, Attempts: 2, LastError: "451 greylisted\x1b[2J\nmore"},
		{ID: 4, RecipientDomain: "b.example", Queued: now.Add(-time.Hour), Attempts: 7, LastError: "451 greylisted", Hold: true, LastTry: true},
	}, 4)
	if q.Total != 4 || q.Stuck != 2 || q.Sending != 1 || q.Held != 1 || !q.Truncated || len(q.Groups) != 1 {
		t.Fatalf("queue = %+v", q)
	}
	g := q.Groups[0]
	if g.Cause != CauseGreylist || g.Count != 2 || g.Held != 1 || g.LastTry != 1 || !g.Oldest.Equal(now.Add(-time.Hour)) || len(g.Domains) != 2 {
		t.Errorf("group = %+v", g)
	}
	if a := g.Messages[0].Answer; strings.ContainsAny(a, "\x1b\n") {
		t.Errorf("answer keeps control codes: %q", a)
	}
}

func TestGiveUpIsNotTheAdviceForATemporaryAnswer(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string]string{
		"transient: 450 4.1.1 User unknown": ActionWait,
		"450 4.1.1 User unknown":            ActionWait,
		"permanent: 550 5.1.1 User unknown": ActionGiveUp,
	} {
		q := GroupQueue([]mail.QueueEntry{{ID: 1, Attempts: 1, LastError: answer}}, 0)
		if g := q.Groups[0]; g.Cause != CauseUnknownAddress || g.Action != want {
			t.Errorf("%q = %s, %s, want %s", answer, g.Cause, g.Action, want)
		}
	}
}

type fakeDNS struct {
	mailrecords.Resolver
	txt   map[string]string
	hosts map[string][]string
	mx    map[string]string
	err   error
}

func (f fakeDNS) LookupHost(_ context.Context, name string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	if v := f.hosts[name]; v != nil {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v := f.txt[name]; v != "" {
		return []string{v}, nil
	}
	if strings.HasPrefix(name, "slow.") {
		return nil, &net.DNSError{Err: "timeout", Name: name, IsTimeout: true}
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeDNS) LookupCNAME(_ context.Context, name string) (string, error) {
	return "", &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
}

func (f fakeDNS) LookupSRV(_ context.Context, _, _, name string) (string, []*net.SRV, error) {
	return "", nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if v := f.mx[name]; v != "" {
		return []*net.MX{{Host: v, Pref: 10}}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func TestDomainComparesRecordsWithTheServer(t *testing.T) {
	t.Parallel()
	const ours, other = "b3VyLWtleQ==", "b3RoZXIta2V5"
	for label, tc := range map[string]struct {
		spf, key  string
		relay     bool
		spfStatus string
		spfFix    bool
		dkim      string
	}{
		"server address":             {"v=spf1 ip4:8.8.8.8 -all", ours, false, StatusPass, false, StatusPass},
		"through mx":                 {"v=spf1 mx -all", ours, false, StatusPass, false, StatusPass},
		"through include":            {"v=spf1 include:good.example -all", ours, false, StatusPass, false, StatusPass},
		"other server only":          {"v=spf1 include:other.example ~all", other, false, StatusWarn, true, StatusFail},
		"include not read":           {"v=spf1 include:slow.example ~all", ours, false, StatusUnknown, false, StatusPass},
		"match after a gone include": {"v=spf1 include:gone.example ip4:8.8.8.8 -all", ours, false, StatusUnknown, false, StatusPass},
		"too many lookups":           {"v=spf1 ip4:8.8.8.8" + strings.Repeat(" a", 11) + " -all", ours, false, StatusFail, false, StatusPass},
		"relay sends for us":         {"v=spf1 include:other.example ~all", ours, true, StatusPass, false, StatusPass},
	} {
		dns := fakeDNS{
			txt: map[string]string{
				"a.example": tc.spf, "s1._domainkey.a.example": "v=DKIM1; k=rsa; p=" + tc.key,
				"good.example": "v=spf1 ip4:8.8.8.0/24 -all", "other.example": "v=spf1 ip4:9.9.9.9 -all",
			},
			mx:    map[string]string{"a.example": "mail.a.example."},
			hosts: map[string][]string{"mail.a.example": {"8.8.8.8"}},
		}
		got := map[string]Check{}
		for _, c := range Domain(t.Context(), dns, Sender{Domain: "a.example", MailHost: "mail.a.example", Selector: "s1", PublicKey: ours,
			IPs: []netip.Addr{netip.MustParseAddr("8.8.8.8")}, Relay: tc.relay}) {
			got[c.ID] = c
		}
		if c := got["spf"]; c.Status != tc.spfStatus || c.Fixable != tc.spfFix {
			t.Errorf("%s: spf = %+v, want %s", label, c, tc.spfStatus)
		}
		if c := got["dkim"]; c.Status != tc.dkim {
			t.Errorf("%s: dkim = %+v, want %s", label, c, tc.dkim)
		}
	}
}

func TestPort25(t *testing.T) {
	t.Parallel()
	dns := fakeDNS{
		mx: map[string]string{"far.example": "mx.far.example.", "two.example": "mx.two.example.", "inside.example": "mx.inside.example."},
		hosts: map[string][]string{
			"mx.far.example":    {"8.8.8.8"},
			"mx.two.example":    {"9.9.9.9"},
			"mx.inside.example": {"10.0.0.5", "127.0.0.1", "169.254.169.254"},
		},
	}
	said := make(chan string, 1)
	var dialed []string
	answer := func(ctx context.Context, _, addr string) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dialed = append(dialed, addr)
		client, server := net.Pipe()
		go func() {
			_, _ = io.WriteString(server, "220 mx.far.example ESMTP\r\n")
			line, _ := bufio.NewReader(server).ReadString('\n')
			said <- line
			_ = server.Close()
		}()
		return client, nil
	}
	p := Probe{Resolver: dns, Dial: answer, Timeout: 5 * time.Second}
	if c := p.Port25(t.Context(), []string{"far.example"}); c.Status != StatusPass || c.Value != "mx.far.example" {
		t.Errorf("open port = %+v", c)
	}
	if got := <-said; got != "QUIT\r\n" || len(dialed) != 1 || dialed[0] != "8.8.8.8:25" {
		t.Errorf("said %q to %v, want only QUIT to the checked address", got, dialed)
	}

	dialed = nil
	if c := p.Port25(t.Context(), []string{"inside.example", "[10.0.0.5]"}); c.Status != StatusUnknown || len(dialed) != 0 {
		t.Errorf("private address = %+v, dialed %v, want no connection", c, dialed)
	}

	p.Timeout = 20 * time.Millisecond
	p.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	both := []string{"far.example", "two.example"}
	if c := p.Port25(t.Context(), both); c.Status != StatusFail || c.Where == "" {
		t.Errorf("blocked port = %+v, want a failure with who to ask", c)
	}
	if c := p.Port25(t.Context(), both[:1]); c.Status != StatusUnknown {
		t.Errorf("one slow receiver = %+v, want unknown", c)
	}
	done, cancel := context.WithCancel(t.Context())
	cancel()
	if c := p.Port25(done, both); c.Status != StatusUnknown {
		t.Errorf("no time left = %+v, want unknown", c)
	}
	slow := p.Dial
	p.Timeout = time.Second
	p.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "9.9.9.9:25" {
			return answer(ctx, network, addr)
		}
		return nil, context.DeadlineExceeded
	}
	if c := p.Port25(t.Context(), both); c.Status != StatusPass {
		t.Errorf("second receiver answers = %+v, want open", c)
	}
	<-said
	p.Dial = func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}
	}
	if c := p.Port25(t.Context(), both); c.Status != StatusWarn || strings.Contains(c.Message, "refused") || !strings.Contains(c.Message, "block port 25") {
		t.Errorf("no route = %+v", c)
	}
	p.Dial = slow
	if c := p.Port25(t.Context(), nil); c.Status != StatusSkipped {
		t.Errorf("empty queue = %+v, want skipped", c)
	}
}

func TestBlockListAnswers(t *testing.T) {
	t.Parallel()
	const name = "8.8.8.8.list.example"
	for label, tc := range map[string]struct {
		dns  fakeDNS
		want string
	}{
		"listed":           {fakeDNS{hosts: map[string][]string{name: {"127.0.0.2"}}}, StatusFail},
		"not listed":       {fakeDNS{}, StatusPass},
		"resolver refused": {fakeDNS{hosts: map[string][]string{name: {"127.255.255.254"}}}, StatusUnknown},
		"timeout":          {fakeDNS{err: &net.DNSError{Err: "timeout", IsTimeout: true}}, StatusUnknown},
	} {
		if c := BlockList(t.Context(), tc.dns, "list.example", "8.8.8.8"); c.Status != tc.want {
			t.Errorf("%s: %+v, want %s", label, c, tc.want)
		}
	}
}

func TestWatchReportsOnlyARightRecordThatWentWrong(t *testing.T) {
	t.Parallel()
	var w Watch
	at := func(status string) []Check { return []Check{{ID: "spf", Target: "a.example", Status: status}} }
	w.Observe(at(StatusFail))
	if len(w.Broken()) != 0 {
		t.Error("a record that never was right is not news")
	}
	w.Observe(at(StatusPass))
	w.Observe(at(StatusUnknown))
	if len(w.Broken()) != 0 {
		t.Error("a DNS outage must not count as a wrong record")
	}
	w.Observe(at(StatusFail))
	w.Observe(at(StatusUnknown))
	if len(w.Broken()) != 1 {
		t.Error("a record that went wrong must stay reported")
	}
	w.Observe(nil, CheckPort25)
	if len(w.Broken()) != 1 {
		t.Error("a run that did not look at SPF must not clear it")
	}
	w.Observe(at(StatusPass))
	if len(w.Broken()) != 0 {
		t.Error("a repaired record must clear")
	}
}
