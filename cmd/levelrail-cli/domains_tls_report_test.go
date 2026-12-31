package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/tlsreport"
)

func TestPrintTLSReportShowsFix(t *testing.T) {
	days := 3
	var out bytes.Buffer
	printTLSReport(&out, []tlsreport.Row{{
		Domain: "a.example.com", Status: tlsreport.StatusFail, Versions: []string{"TLS 1.2", "TLS 1.3"}, DaysLeft: &days,
		Issues: []tlsreport.Issue{{Code: tlsreport.IssueExpiresSoon, Fix: "Renew it."}},
	}}, 2)
	for _, want := range []string{"1.2,1.3", "a.example.com: Renew it.", "2 more domains"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
