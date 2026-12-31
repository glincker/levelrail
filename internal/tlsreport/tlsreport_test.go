package tlsreport

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cutoververify"
)

func report(days int, issuer string, chain int, versions ...string) cutoververify.TLSVersionReport {
	var r cutoververify.TLSVersionReport
	for _, v := range versions {
		r.Versions = append(r.Versions, cutoververify.TLSVersionResult{Version: v, Accepted: true})
	}
	for range chain {
		r.Chain = append(r.Chain, cutoververify.TLSChainCert{Subject: "leaf", Issuer: issuer, NotAfter: time.Unix(0, 0).AddDate(0, 0, days)})
	}
	return r
}

func TestAnalyze(t *testing.T) {
	cases := []struct {
		name   string
		rep    cutoververify.TLSVersionReport
		policy string
		status string
		codes  []string
	}{
		{"healthy", report(60, "ca", 2, "TLS 1.2", "TLS 1.3"), "1.2", StatusOK, []string{}},
		{"unreachable", cutoververify.TLSVersionReport{}, "1.2", StatusUnknown, []string{IssueUnreachable}},
		{"expired legacy", report(-1, "ca", 2, "TLS 1.0", "TLS 1.3"), "1.2", StatusFail, []string{IssueExpired, IssueLegacyProtocol}},
		{"below policy", report(10, "ca", 1, "TLS 1.2"), "1.3", StatusWarn, []string{IssueExpiresSoon, IssueIncompleteChain, IssueBelowPolicy, IssueNoTLS13}},
		{"self signed", report(60, "leaf", 1, "TLS 1.3"), "1.2", StatusFail, []string{IssueSelfSigned}},
	}
	for _, c := range cases {
		row := Analyze(Target{Domain: "a.example.com"}, c.rep, c.policy, time.Unix(0, 0))
		codes := []string{}
		for _, i := range row.Issues {
			codes = append(codes, i.Code)
			if i.Fix == "" {
				t.Errorf("%s: %s has no fix", c.name, i.Code)
			}
		}
		if row.Status != c.status || !slices.Equal(codes, c.codes) {
			t.Errorf("%s: status %s codes %v, want %s %v", c.name, row.Status, codes, c.status, c.codes)
		}
	}
}

func TestRunSortsWorstFirst(t *testing.T) {
	probe := func(_ context.Context, d string) cutoververify.TLSVersionReport {
		if d == "bad.example.com" {
			return report(-1, "ca", 2, "TLS 1.3")
		}
		return report(60, "ca", 2, "TLS 1.3")
	}
	rows := Run(context.Background(), []Target{{Domain: "a.example.com"}, {Domain: "bad.example.com"}}, probe, "1.2", 2, time.Unix(0, 0))
	if len(rows) != 2 || rows[0].Domain != "bad.example.com" || rows[1].Status != StatusOK {
		t.Fatalf("rows = %+v", rows)
	}
}
