// Package tlsreport judges what each owned domain serves over TLS and what to fix.
package tlsreport

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cutoververify"
)

// Row statuses, worst first.
const (
	StatusFail    = "fail"
	StatusWarn    = "warn"
	StatusUnknown = "unknown"
	StatusOK      = "ok"
)

// Issue codes.
const (
	IssueUnreachable     = "unreachable"
	IssueExpired         = "expired"
	IssueExpiresSoon     = "expires_soon"
	IssueLegacyProtocol  = "legacy_protocol"
	IssueBelowPolicy     = "below_policy"
	IssueNoTLS13         = "no_tls13"
	IssueSelfSigned      = "self_signed"
	IssueIncompleteChain = "incomplete_chain"
)

// Day windows for certificate expiry.
const (
	FailDays = 7
	WarnDays = 21
)

var fixes = map[string]string{
	IssueUnreachable:     "Point DNS at your server and open port 443, then run domains diagnose.",
	IssueExpired:         "Renew the certificate now, or upload a new one.",
	IssueExpiresSoon:     "Check that renewal works with domains fix-https, or upload a new certificate.",
	IssueLegacyProtocol:  "Turn off TLS 1.0 and 1.1 on whatever answers for this domain, such as a CDN or proxy.",
	IssueBelowPolicy:     "The ingress requires TLS 1.3 but this domain accepts 1.2; set the same floor on the CDN or proxy in front.",
	IssueNoTLS13:         "Enable TLS 1.3 on whatever answers for this domain.",
	IssueSelfSigned:      "Replace the self signed certificate with one from a public certificate authority.",
	IssueIncompleteChain: "Upload the full chain, including the intermediate certificates.",
}

// Issue is one problem and its fix.
type Issue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Fix      string `json:"fix"`
}

// Row is one domain's verdict.
type Row struct {
	Domain   string     `json:"domain"`
	App      string     `json:"app"`
	Status   string     `json:"status"`
	Versions []string   `json:"versions"`
	Chain    []string   `json:"chain"`
	DaysLeft *int       `json:"days_left,omitempty"`
	NotAfter *time.Time `json:"not_after,omitempty"`
	Issues   []Issue    `json:"issues"`
}

// Target is one domain to probe; the caller guarantees it owns it.
type Target struct {
	Domain string
	App    string
}

// Probe handshakes one domain; it must refuse private addresses.
type Probe func(ctx context.Context, domain string) cutoververify.TLSVersionReport

func (r *Row) add(code, severity string) {
	r.Issues = append(r.Issues, Issue{Code: code, Severity: severity, Fix: fixes[code]})
	if rank(severity) < rank(r.Status) {
		r.Status = severity
	}
}

func rank(status string) int {
	return slices.Index([]string{StatusFail, StatusWarn, StatusUnknown, StatusOK}, status)
}

// Analyze judges one probe result. policyMin is the ingress TLS floor, "1.2" or "1.3".
func Analyze(t Target, rep cutoververify.TLSVersionReport, policyMin string, now time.Time) Row {
	row := Row{Domain: t.Domain, App: t.App, Status: StatusOK, Versions: []string{}, Chain: []string{}, Issues: []Issue{}}
	for _, v := range rep.Versions {
		if v.Accepted {
			row.Versions = append(row.Versions, v.Version)
		}
	}
	if len(row.Versions) == 0 {
		row.Status = StatusUnknown
		row.add(IssueUnreachable, StatusUnknown)
		return row
	}
	for _, c := range rep.Chain {
		row.Chain = append(row.Chain, c.Subject)
	}
	if len(rep.Chain) > 0 {
		leaf := rep.Chain[0]
		notAfter := leaf.NotAfter.UTC()
		left := notAfter.Sub(now)
		days := int(left / (24 * time.Hour))
		row.NotAfter, row.DaysLeft = &notAfter, &days
		switch {
		case left <= 0:
			row.add(IssueExpired, StatusFail)
		case days < FailDays:
			row.add(IssueExpiresSoon, StatusFail)
		case days < WarnDays:
			row.add(IssueExpiresSoon, StatusWarn)
		}
		switch {
		case leaf.Subject == leaf.Issuer:
			row.add(IssueSelfSigned, StatusFail)
		case len(rep.Chain) == 1:
			row.add(IssueIncompleteChain, StatusWarn)
		}
	}
	has := func(v string) bool { return slices.Contains(row.Versions, v) }
	if has("TLS 1.0") || has("TLS 1.1") {
		row.add(IssueLegacyProtocol, StatusFail)
	}
	if policyMin == "1.3" && has("TLS 1.2") {
		row.add(IssueBelowPolicy, StatusWarn)
	}
	if !has("TLS 1.3") {
		row.add(IssueNoTLS13, StatusWarn)
	}
	return row
}

// Run probes every target with a bounded worker pool and returns worst rows first.
func Run(ctx context.Context, targets []Target, probe Probe, policyMin string, workers int, now time.Time) []Row {
	rows := make([]Row, len(targets))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range max(workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				rows[i] = Analyze(targets[i], probe(ctx, targets[i].Domain), policyMin, now)
			}
		}()
	}
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	sort.SliceStable(rows, func(a, b int) bool {
		if ra, rb := rank(rows[a].Status), rank(rows[b].Status); ra != rb {
			return ra < rb
		}
		return rows[a].Domain < rows[b].Domain
	})
	return rows
}
