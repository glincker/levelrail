package cloudflarehub

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseDNSImportBIND(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"origin ttl and relative names", "$ORIGIN example.com.\n$TTL 300\nwww IN A 1.2.3.4\n@ IN AAAA 2001:db8::1\n",
			[]string{"A www.example.com 1.2.3.4 - 300", "AAAA example.com 2001:db8::1 - 300"}},
		{"absolute name and cname target", "blog.example.com. 120 IN CNAME target.example.net.\n",
			[]string{"CNAME blog.example.com target.example.net - 120"}},
		{"mx with relative target", "@ 60 IN MX 10 mail\n", []string{"MX example.com mail.example.com 10 60"}},
		{"txt quoted and multi string", "@ 60 IN TXT \"v=spf1 \" \"-all\"\n", []string{"TXT example.com v=spf1 -all - 60"}},
		{"srv", "_sip._tcp 60 IN SRV 5 10 5060 sip.example.com.\n", []string{"SRV _sip._tcp.example.com 10 5060 sip.example.com 5 60"}},
		{"caa", "@ 60 IN CAA 0 issue \"letsencrypt.org\"\n", []string{"CAA example.com 0 issue \"letsencrypt.org\" - 60"}},
		{"apex ns and soa are skipped, other ns kept", "@ 60 IN NS ns1.cf.com.\n@ 60 IN SOA a.b. c.d. 1 2 3 4 5\nsub 60 IN NS ns2.cf.com.\n",
			[]string{"NS sub.example.com ns2.cf.com - 60"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recs, errs, err := ParseDNSImport(DNSFormatBIND, tc.text, "example.com")
			if err != nil || len(errs) != 0 {
				t.Fatalf("parse: %v %v", err, errs)
			}
			var got []string
			for _, r := range recs {
				prio := "-"
				if r.Priority != nil {
					prio = fmt.Sprint(*r.Priority)
				}
				got = append(got, fmt.Sprintf("%s %s %s %s %d", r.Type, r.Name, r.Content, prio, r.TTL))
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestParseDNSImportBadBINDNamesLine(t *testing.T) {
	_, _, err := ParseDNSImport(DNSFormatBIND, "ok 60 IN A 1.2.3.4\nbad 60 IN A not-an-ip\n", "example.com")
	if err == nil || !strings.Contains(err.Error(), "line") {
		t.Fatalf("want a line number in %v", err)
	}
}
