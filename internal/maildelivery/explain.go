// Package maildelivery explains why queued mail does not leave: it turns the
// receiving server's answer into a cause, groups the queue and checks the setup.
package maildelivery

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/mail"
)

// Causes a queued message can be stuck for.
const (
	CausePort25         = "port_blocked"
	CauseReverseName    = "reverse_name"
	CauseSPF            = "spf"
	CauseDKIM           = "dkim"
	CauseDMARC          = "dmarc"
	CauseBlockList      = "block_list"
	CauseGreylist       = "greylisting"
	CauseUnknownAddress = "unknown_address"
	CauseMailboxFull    = "mailbox_full"
	CauseCertificate    = "certificate"
	CauseRateLimit      = "rate_limit"
	CauseUnknown        = "unknown"
)

// What helps against a cause.
const (
	ActionPort25  = "open_port25"
	ActionReverse = "set_reverse_name"
	ActionDNS     = "fix_dns"
	ActionDelist  = "ask_removal"
	ActionWait    = "wait"
	ActionGiveUp  = "give_up"
	ActionRead    = "read_answer"
)

type causeInfo struct{ action, summary, next string }

var causes = map[string]causeInfo{
	CausePort25:         {ActionPort25, "the receiving server could not be reached on port 25", "Run the delivery check. If port 25 is blocked, ask your server host to open it."},
	CauseReverseName:    {ActionReverse, "the reverse DNS name of the server is missing or does not match", "Set the reverse DNS name at the company that hosts the server, then send again."},
	CauseSPF:            {ActionDNS, "the receiver could not confirm that this server may send for the domain (SPF or DKIM)", "Add the missing DNS records, then send again."},
	CauseDKIM:           {ActionDNS, "the DKIM signature was refused", "Add the DKIM record, then send again."},
	CauseDMARC:          {ActionDNS, "the mail does not pass the domain's DMARC rule", "Fix SPF and DKIM for the sending domain, then send again."},
	CauseBlockList:      {ActionDelist, "the server address is on a block list", "Ask the list named in the answer to remove the address, then send again."},
	CauseGreylist:       {ActionWait, "the receiver asks new senders to come back later", "Nothing to do: the next attempt normally goes through."},
	CauseUnknownAddress: {ActionGiveUp, "the address does not exist", "Check the address with the sender, or give up on the message."},
	CauseMailboxFull:    {ActionWait, "the receiving mailbox is full", "Wait until the recipient makes room, or give up on the message."},
	CauseCertificate:    {ActionRead, "a secure connection could not be set up", "Read the answer: the certificate or the encryption rule of one side does not fit."},
	CauseRateLimit:      {ActionWait, "the receiver accepts less mail from this server for now", "Send less mail for a while. The mail server tries again by itself."},
	CauseUnknown:        {ActionRead, "the answer is not one Levelrail knows", "Read the answer of the receiving server."},
}

// KnownCause reports whether c is a cause this package can return.
func KnownCause(c string) bool { _, ok := causes[c]; return ok }

// Summary is the plain sentence for a cause.
func Summary(c string) string { return causes[c].summary }

type rule struct {
	cause string
	codes []string // enhanced status codes
	text  *regexp.Regexp
}

// rules run in order for the text and then again for the codes: words say more
// than 5.7.1, which large mail hosts use for almost everything.
var rules = []rule{
	{CauseGreylist, nil, regexp.MustCompile(`gr[ae]y-? ?list`)},
	{CauseReverseName, []string{"5.7.25", "4.7.25"}, regexp.MustCompile(`\bptr\b|reverse dns|\brdns\b|reverse hostname|reverse lookup|cannot find your (reverse )?host ?name|no reverse`)},
	{CauseBlockList, nil, regexp.MustCompile(`spamhaus|spamcop|barracudacentral|block ?list|blacklist|\bdnsbl\b|\brbl\b|banned sending ip|\blisted (at|in|on|by)\b`)},
	{CauseDMARC, []string{"5.7.509", "5.7.515", "4.7.40", "5.7.40"}, regexp.MustCompile(`\bdmarc\b`)},
	{CauseSPF, []string{"5.7.23", "5.7.24", "5.7.26", "4.7.26", "5.7.27", "4.7.27"}, regexp.MustCompile(`\bspf\b|sender policy framework|sender is unauthenticated`)},
	{CauseDKIM, []string{"5.7.20", "5.7.21", "5.7.22", "5.7.30", "4.7.30"}, regexp.MustCompile(`\bdkim\b`)},
	{CauseCertificate, []string{"5.7.29", "4.7.29"}, regexp.MustCompile(`x509|certificate|tls handshake|handshake failure|\bmta-sts\b|requiretls|tls verification`)},
	{CauseMailboxFull, []string{"5.2.2", "4.2.2"}, regexp.MustCompile(`over ?quota|quota exceeded|mailbox (is )?full|out of storage|insufficient storage`)},
	{CauseRateLimit, []string{"4.7.28", "5.7.28", "4.7.650"}, regexp.MustCompile(`rate.?limit|unusual rate|too many (messages|connections|emails|recipients)|unexpected volume|throttl|sending rate|try again later.*volume`)},
	{CauseUnknownAddress, []string{"5.1.1", "4.1.1", "5.1.10", "5.1.2", "5.4.1"}, regexp.MustCompile(`user unknown|unknown user|no such (user|recipient|mailbox)|does not exist|doesn't have a|recipientnotfound|recipient not found|mailbox not found|invalid recipient|no such host|does not accept (e-?)?mail`)},
	{CausePort25, nil, regexp.MustCompile(`\bdial(ing)?\b.*(timeout|timed out|refused|unreachable|no route)`)},
}

var enhancedCode = regexp.MustCompile(`(?:^|[^0-9.])([245]\.[0-9]{1,3}\.[0-9]{1,3})(?:[^0-9.]|\.?$|\.[^0-9])`)

var (
	deadAddressCode = regexp.MustCompile(`(^|[^0-9.])(5\.1\.[0-9]{1,3}|4\.1\.1)([^0-9]|$)`)
	temporaryAnswer = regexp.MustCompile(`^transient:|(^|:\s*)4[0-9]{2}[ -]|(^|[^0-9.])4\.[0-9]{1,3}\.[0-9]{1,3}`)
)

// Explain names the cause behind a receiving server's answer.
func Explain(answer string) string {
	// ref: a091b4675a94
	low := strings.ToLower(answer)
	// An answer about the sender's address says nothing about the recipient.
	aboutSender := strings.Contains(low, "sender address")
	for _, r := range rules {
		if r.cause == CauseUnknownAddress && aboutSender {
			continue
		}
		if r.text.MatchString(low) {
			return r.cause
		}
	}
	// Large hosts say "mailbox unavailable" for refused mail too, so the code has to agree.
	if !aboutSender && strings.Contains(low, "mailbox unavailable") && deadAddressCode.MatchString(low) {
		return CauseUnknownAddress
	}
	for _, m := range enhancedCode.FindAllStringSubmatch(low, -1) {
		for _, r := range rules {
			if slices.Contains(r.codes, m[1]) && (r.cause != CauseUnknownAddress || !aboutSender) {
				return r.cause
			}
		}
	}
	return CauseUnknown
}

// maxAnswerRunes bounds foreign text that is copied into responses.
const maxAnswerRunes = 400

// PlainText drops control and format characters from a foreign server's text and cuts it.
func PlainText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
	if rs := []rune(s); len(rs) > maxAnswerRunes {
		return string(rs[:maxAnswerRunes]) + "..."
	}
	return s
}

// Message is one stuck message: delivery metadata only, never an address or subject.
type Message struct {
	ID          int64     `json:"id"`
	Domain      string    `json:"domain"`
	Cause       string    `json:"cause"`
	Attempts    int       `json:"attempts"`
	Queued      time.Time `json:"queued"`
	NextAttempt time.Time `json:"next_attempt"`
	Hold        bool      `json:"hold"`
	LastTry     bool      `json:"last_try"`
	Answer      string    `json:"answer"`
	// SenderDomain may belong to a team the caller cannot read, so it is never sent out.
	SenderDomain string `json:"-"`
}

// DomainCount is how many messages of a cause go to one receiving domain.
type DomainCount struct {
	Domain string `json:"domain"`
	Count  int    `json:"count"`
}

// Group is every stuck message with the same cause.
type Group struct {
	Cause    string        `json:"cause"`
	Action   string        `json:"action"`
	Summary  string        `json:"summary"`
	NextStep string        `json:"next_step"`
	Count    int           `json:"count"`
	Held     int           `json:"held"`
	LastTry  int           `json:"last_try"`
	Oldest   time.Time     `json:"oldest"`
	Domains  []DomainCount `json:"domains"`
	Messages []Message     `json:"messages"`
	// RetryAt is set while a retry of this cause has to wait.
	RetryAt *time.Time `json:"retry_at,omitempty"`
}

// Queue is the grouped queue.
type Queue struct {
	Total   int `json:"total"`
	Stuck   int `json:"stuck"`
	Held    int `json:"held"`
	Sending int `json:"sending"`
	// Truncated is true when the queue may hold more messages than were read.
	Truncated bool    `json:"truncated"`
	Groups    []Group `json:"groups"`
}

// Stuck turns a queue entry into a stuck message; ok is false while it waits for its first attempt or is being sent.
func Stuck(e mail.QueueEntry) (Message, bool) {
	if e.Sending || e.Attempts == 0 || e.LastError == "" {
		return Message{}, false
	}
	return Message{
		ID: e.ID, Domain: PlainText(e.RecipientDomain), Cause: Explain(e.LastError), Attempts: e.Attempts, Queued: e.Queued,
		NextAttempt: e.NextAttempt, Hold: e.Hold, LastTry: e.LastTry, Answer: PlainText(e.LastError),
		SenderDomain: e.SenderDomain,
	}, true
}

// GroupQueue groups the entries by cause, largest group first. limit is the read limit the entries were listed with.
func GroupQueue(entries []mail.QueueEntry, limit int) Queue {
	out := Queue{Total: len(entries), Truncated: limit > 0 && len(entries) >= limit, Groups: []Group{}}
	byCause := map[string]*Group{}
	for _, e := range entries {
		if e.Hold {
			out.Held++
		}
		if e.Sending {
			out.Sending++
		}
		m, ok := Stuck(e)
		if !ok {
			continue
		}
		out.Stuck++
		g := byCause[m.Cause]
		if g == nil {
			info := causes[m.Cause]
			g = &Group{Cause: m.Cause, Action: info.action, Summary: info.summary, NextStep: info.next, Oldest: m.Queued}
			byCause[m.Cause] = g
		}
		g.Count++
		// The receiver may still take this mail, so giving up is not the first advice.
		if g.Action == ActionGiveUp && temporaryAnswer.MatchString(strings.ToLower(m.Answer)) {
			g.Action = ActionWait
		}
		if m.Hold {
			g.Held++
		}
		if m.LastTry {
			g.LastTry++
		}
		if m.Queued.Before(g.Oldest) {
			g.Oldest = m.Queued
		}
		if i := slices.IndexFunc(g.Domains, func(d DomainCount) bool { return d.Domain == m.Domain }); i >= 0 {
			g.Domains[i].Count++
		} else {
			g.Domains = append(g.Domains, DomainCount{Domain: m.Domain, Count: 1})
		}
		g.Messages = append(g.Messages, m)
	}
	for _, g := range byCause {
		slices.SortFunc(g.Domains, func(a, b DomainCount) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Domain, b.Domain))
		})
		out.Groups = append(out.Groups, *g)
	}
	slices.SortFunc(out.Groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Cause, b.Cause))
	})
	return out
}
